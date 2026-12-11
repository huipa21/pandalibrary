package pdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"sort"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	pdfcpu "github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/richardwilkes/pdfview"
	_ "golang.org/x/image/webp"

	"pandalibrary/internal/extract"
)

func Register(registry *extract.Registry) error {
	return registry.Register(extract.FormatPDF, Extract)
}

func Extract(ctx context.Context, input io.ReaderAt, size int64, _ string) (extract.Metadata, error) {
	if ctx == nil || input == nil || size <= 0 {
		return extract.Metadata{}, fmt.Errorf("%w: PDF input and context are required", extract.ErrInvalidInput)
	}
	if size > extract.MaxCompressedInput {
		return extract.Metadata{}, fmt.Errorf("%w: PDF is %d bytes", extract.ErrTooLarge, size)
	}
	if err := ctx.Err(); err != nil {
		return extract.Metadata{}, err
	}

	config := newConfiguration()

	pdfContext, err := api.ReadContext(ctx, io.NewSectionReader(input, 0, size), config)
	if err != nil {
		return extract.Metadata{}, pdfError(ctx, err)
	}
	if pdfContext == nil || pdfContext.XRefTable == nil {
		return extract.Metadata{}, fmt.Errorf("%w: PDF parser returned no document", extract.ErrInvalidInput)
	}
	// An /Encrypt entry does not necessarily mean a password is required. PDFs
	// can be owner-password-only (empty user password) and still open normally.
	// pdfcpu reports ErrWrongPassword or ErrOwnerPasswordRequired when user
	// credentials are actually needed, so reject only those errors below.
	if err := api.ValidateContext(ctx, pdfContext); err != nil {
		return extract.Metadata{}, pdfError(ctx, err)
	}
	if pdfContext.PageCount <= 0 {
		return extract.Metadata{}, fmt.Errorf("%w: PDF has no pages", extract.ErrInvalidInput)
	}
	if err := ctx.Err(); err != nil {
		return extract.Metadata{}, err
	}

	blankPages, err := countBlankPages(ctx, pdfContext)
	if err != nil {
		return extract.Metadata{}, err
	}

	metadata := extract.Metadata{
		Title:          strings.TrimSpace(pdfContext.Title),
		Description:    optionalString(pdfContext.Subject),
		PageCount:      &pdfContext.PageCount,
		BlankPageCount: blankPages,
	}
	if author := strings.TrimSpace(pdfContext.Author); author != "" {
		metadata.Authors = []extract.Author{{Name: author, Role: "author"}}
	}
	metadata.Tags = parseKeywords(pdfContext.Keywords)
	cover, err := firstPageCover(ctx, input, size)
	if err != nil {
		return extract.Metadata{}, err
	}
	metadata.Cover = cover
	return metadata, nil
}

// Cover rendering bounds page rasterization so importing a PDF never reads an
// unbounded document into memory or emits an oversized cover blob.
const (
	// maxRenderInput is the largest PDF copied into memory for rasterization.
	maxRenderInput = 64 << 20
	// coverRenderEdge is the longest edge of the rendered cover in pixels. It
	// matches covers.MaxFullEdge, the limit cover normalization keeps.
	coverRenderEdge = 1200
	// coverRenderCache bounds the renderer's decoded resource cache.
	coverRenderCache = 32 << 20
	// blankCoverRatio is the share of page pixels that must differ from the
	// page background before a render counts as cover artwork.
	blankCoverRatio  = 0.002
	coverJPEGQuality = 88
	// blankPagePathThreshold is the number of path operators above which a page
	// counts as drawn artwork. A Calibre-style blank page paints one white
	// rectangle (clip + fill, four operators); a table or illustration draws
	// many more. Staying above six keeps the scan conservative.
	blankPagePathThreshold = 6
	// maxBlankPageScanPages bounds the one-time import scan. Larger documents
	// skip the warning instead of spending unbounded import time.
	maxBlankPageScanPages = 5000
	// maxBlankPageContentBytes bounds one page's decompressed content stream.
	maxBlankPageContentBytes = 4 << 20
)

// countBlankPages reports pages whose content stream paints nothing but a
// background. PDF→PDF conversions occasionally drop a chapter body and leave
// white pages behind; every viewer then renders them blank, so the importer
// surfaces the count instead of letting readers mistake it for a render bug.
//
// The scan is deliberately conservative: text, image and form operators all
// count as content, and a page that cannot be inspected aborts the scan with a
// zero count. A missed warning is preferable to a false accusation.
func countBlankPages(ctx context.Context, document *model.Context) (int, error) {
	if document.PageCount <= 0 || document.PageCount > maxBlankPageScanPages {
		return 0, nil
	}
	blank := 0
	for page := 1; page <= document.PageCount; page++ {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		reader, err := pdfcpu.ExtractPageContent(ctx, document, page)
		if err != nil {
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			return 0, nil
		}
		if reader == nil {
			blank++
			continue
		}
		content, err := io.ReadAll(io.LimitReader(reader, maxBlankPageContentBytes))
		if err != nil {
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			return 0, nil
		}
		if !pageHasVisibleContent(content) {
			blank++
		}
	}
	return blank, nil
}

// pageHasVisibleContent scans a decompressed content stream for operators that
// paint text, raster images, form XObjects or vector artwork. Strings and
// comments are skipped so their contents cannot be mistaken for operators.
func pageHasVisibleContent(content []byte) bool {
	text, xobjects, shading, paths := 0, 0, 0, 0
	for i := 0; i < len(content); {
		switch c := content[i]; {
		case c == '%':
			for i < len(content) && content[i] != '\n' && content[i] != '\r' {
				i++
			}
		case c == '(':
			i = skipLiteralString(content, i)
		case c == '<':
			if i+1 < len(content) && content[i+1] == '<' {
				i += 2
			} else {
				i = skipHexString(content, i)
			}
		case c == '\'' || c == '"':
			text++
			i++
		case isPDFWhitespace(c) || isPDFDelimiter(c):
			i++
		default:
			start := i
			for i < len(content) && !isPDFWhitespace(content[i]) && !isPDFDelimiter(content[i]) {
				i++
			}
			switch string(content[start:i]) {
			case "Tj", "TJ":
				text++
			case "Do", "BI":
				xobjects++
			case "sh":
				shading++
			case "re", "m", "l", "c", "v", "y", "f", "F", "f*", "S", "s", "B", "B*", "b", "b*", "n", "W", "W*":
				paths++
			}
		}
	}
	return text > 0 || xobjects > 0 || shading > 0 || paths > blankPagePathThreshold
}

func skipLiteralString(content []byte, start int) int {
	depth := 0
	for i := start; i < len(content); i++ {
		switch content[i] {
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(content)
}

func skipHexString(content []byte, start int) int {
	for i := start + 1; i < len(content); i++ {
		if content[i] == '>' {
			return i + 1
		}
	}
	return len(content)
}

func isPDFWhitespace(c byte) bool {
	switch c {
	case ' ', '\t', '\r', '\n', '\f', 0:
		return true
	default:
		return false
	}
}

func isPDFDelimiter(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	default:
		return false
	}
}

// firstPageCover rasterizes page 1, so designed covers keep the title, rule
// lines and logos drawn as vector content instead of only the largest embedded
// image. Rendering is best effort: oversized documents and pages the renderer
// cannot draw fall back to the largest embedded image on page 1, so a cover
// problem never discards valid document metadata.
func firstPageCover(ctx context.Context, input io.ReaderAt, size int64) ([]byte, error) {
	cover, err := renderFirstPageCover(ctx, input, size)
	if err == nil && len(cover) > 0 {
		return cover, nil
	}
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	return firstPageEmbeddedCover(ctx, input, size)
}

// renderFirstPageCover encodes page 1 as a white-backed JPEG. Pages carry an
// alpha channel and usually paint no background, so the render is composited
// onto white before JPEG encoding drops the alpha channel.
func renderFirstPageCover(ctx context.Context, input io.ReaderAt, size int64) ([]byte, error) {
	if size <= 0 || size > maxRenderInput {
		return nil, fmt.Errorf("render page 1: %d bytes is outside the render window", size)
	}
	data, err := io.ReadAll(io.NewSectionReader(input, 0, size))
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	document, err := pdfview.New(data, coverRenderCache)
	if err != nil {
		return nil, err
	}
	defer document.Release()
	if document.PageCount() == 0 {
		return nil, errors.New("render page 1: document has no pages")
	}
	page, err := document.RenderPageForSize(0, coverRenderEdge, coverRenderEdge, 0, "")
	if err != nil {
		return nil, err
	}
	if page == nil || page.Image == nil {
		return nil, errors.New("render page 1: no image returned")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bounds := page.Image.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return nil, fmt.Errorf("render page 1: %dx%d image", bounds.Dx(), bounds.Dy())
	}
	if blankRenderedPage(page.Image) {
		return nil, errors.New("render page 1: page has no visible content")
	}

	opaque := image.NewRGBA(bounds)
	draw.Draw(opaque, bounds, image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(opaque, bounds, page.Image, bounds.Min, draw.Over)
	var cover bytes.Buffer
	if err := jpeg.Encode(&cover, opaque, &jpeg.Options{Quality: coverJPEGQuality}); err != nil {
		return nil, err
	}
	if cover.Len() > extract.MaxCoverEntrySize {
		return nil, fmt.Errorf("render page 1: cover is %d bytes", cover.Len())
	}
	return cover.Bytes(), nil
}

// blankRenderedPage reports whether the render is indistinguishable from its
// background. Rendered pages leave unpainted areas transparent, so a page whose
// content the renderer could not draw arrives as one uniform color.
func blankRenderedPage(rendered *image.NRGBA) bool {
	bounds := rendered.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return true
	}
	background := rendered.NRGBAAt(bounds.Min.X, bounds.Min.Y)
	painted := 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if pixel := rendered.NRGBAAt(x, y); pixel != background {
				painted++
			}
		}
	}
	return float64(painted)/float64(width*height) < blankCoverRatio
}

// firstPageEmbeddedCover returns the largest supported image on page 1, the
// cover source of scanned PDFs.
func firstPageEmbeddedCover(ctx context.Context, input io.ReaderAt, size int64) ([]byte, error) {
	images, _ := api.ExtractImagesRaw(ctx, io.NewSectionReader(input, 0, size), []string{"1"}, newConfiguration())
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}

	var cover []byte
	var coverPixels int64
	for _, page := range images {
		for _, imageInfo := range page {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if imageInfo.Reader == nil {
				continue
			}
			data, readErr := io.ReadAll(io.LimitReader(imageInfo.Reader, extract.MaxCoverEntrySize+1))
			if readErr != nil || len(data) == 0 || len(data) > extract.MaxCoverEntrySize {
				continue
			}
			config, format, decodeErr := image.DecodeConfig(bytes.NewReader(data))
			if decodeErr != nil || config.Width <= 0 || config.Height <= 0 || !coverImageFormat(format) {
				continue
			}
			pixels := int64(config.Width) * int64(config.Height)
			if pixels > 20_000_000 || pixels <= coverPixels {
				continue
			}
			cover = data
			coverPixels = pixels
		}
	}

	return cover, nil
}

func coverImageFormat(format string) bool {
	switch format {
	case "jpeg", "png", "gif", "webp":
		return true
	default:
		return false
	}
}

// newConfiguration builds a stateless pdfcpu configuration. PDF metadata
// extraction must not depend on a writable user config, font or certificate
// directory (for example in the container's scratch filesystem).
func newConfiguration() *model.Configuration {
	config := model.NewStatelessConfiguration()
	config.Limits.MaxInputBytes = extract.MaxCompressedInput
	config.Limits.MaxObjectBytes = 16 << 20
	config.Limits.MaxStreamBytes = 64 << 20
	config.Limits.MaxDecodeBytes = 64 << 20
	config.Limits.MaxImagePixels = 20_000_000
	config.Limits.MaxImageBytes = 80 << 20
	config.Limits.MaxObjectCount = 1_000_000
	config.Limits.MaxObjectStreamCount = 100_000
	config.Limits.MaxObjectStreamFirst = 8 << 20
	config.Limits.MaxXRefEntries = 1_000_000
	config.Limits.MaxRecursionDepth = 100
	return config
}

func pdfError(ctx context.Context, err error) error {
	if contextErr := ctx.Err(); contextErr != nil {
		return contextErr
	}
	if errors.Is(err, pdfcpu.ErrWrongPassword) || errors.Is(err, pdfcpu.ErrOwnerPasswordRequired) {
		return fmt.Errorf("%w: encrypted PDFs are not supported: %v", extract.ErrUnsupportedFormat, err)
	}
	return fmt.Errorf("%w: parse PDF: %v", extract.ErrInvalidInput, err)
}

func optionalString(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

func parseKeywords(value string) []string {
	seen := make(map[string]struct{})
	var result []string
	for _, keyword := range strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ';'
	}) {
		keyword = strings.TrimSpace(keyword)
		if keyword == "" {
			continue
		}
		if _, exists := seen[keyword]; exists {
			continue
		}
		seen[keyword] = struct{}{}
		result = append(result, keyword)
	}
	sort.Strings(result)
	return result
}
