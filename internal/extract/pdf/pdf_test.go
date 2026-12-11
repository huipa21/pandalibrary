package pdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"pandalibrary/internal/extract"
)

func TestExtractPDFInfoAndPageCount(t *testing.T) {
	data := makePDF(t, `/Title (Fixture Title) /Author (Ada Example) /Subject (A short description) /Keywords (art, history; fiction)`)
	metadata, err := Extract(context.Background(), bytes.NewReader(data), int64(len(data)), "ignored.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Title != "Fixture Title" || metadata.Description == nil || *metadata.Description != "A short description" {
		t.Fatalf("unexpected descriptive metadata: %#v", metadata)
	}
	if len(metadata.Authors) != 1 || metadata.Authors[0] != (extract.Author{Name: "Ada Example", Role: "author"}) {
		t.Fatalf("unexpected authors: %#v", metadata.Authors)
	}
	if len(metadata.Tags) != 3 || metadata.Tags[0] != "art" || metadata.Tags[1] != "fiction" || metadata.Tags[2] != "history" {
		t.Fatalf("unexpected keywords: %#v", metadata.Tags)
	}
	if metadata.PageCount == nil || *metadata.PageCount != 1 {
		t.Fatalf("page count = %#v, want 1", metadata.PageCount)
	}
	if len(metadata.Cover) != 0 {
		t.Fatal("blank PDF page must not produce a cover")
	}
}

func TestExtractPDFRendersFirstPageAsCover(t *testing.T) {
	document := imageCoverPDF(t)

	metadata, err := Extract(context.Background(), bytes.NewReader(document), int64(len(document)), "scan.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if len(metadata.Cover) == 0 {
		t.Fatal("PDF first page was not rendered as a cover")
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(metadata.Cover))
	if err != nil {
		t.Fatalf("decode cover: %v", err)
	}
	if format != "jpeg" || config.Height != 1200 {
		t.Fatalf("cover = %s %dx%d, want a jpeg 1200 px tall", format, config.Width, config.Height)
	}
	ratio := float64(config.Width) / float64(config.Height)
	if ratio < 0.65 || ratio > 0.68 {
		t.Fatalf("cover aspect ratio = %f, want the rendered 2:3 page", ratio)
	}
}

func TestExtractPDFRendersDesignedCoverInsteadOfEmbeddedImage(t *testing.T) {
	document := designedCoverPDF()

	metadata, err := Extract(context.Background(), bytes.NewReader(document), int64(len(document)), "designed.pdf")
	if err != nil {
		t.Fatal(err)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(metadata.Cover))
	if err != nil {
		t.Fatalf("decode cover: %v", err)
	}
	if format != "jpeg" || config.Height != 1200 {
		t.Fatalf("cover = %s %dx%d, want jpeg 1200 px tall", format, config.Width, config.Height)
	}
	ratio := float64(config.Width) / float64(config.Height)
	if ratio < 0.76 || ratio > 0.79 {
		t.Fatalf("cover aspect ratio = %f, want the 612x792 page ratio", ratio)
	}
	cover, _, err := image.Decode(bytes.NewReader(metadata.Cover))
	if err != nil {
		t.Fatalf("decode cover pixels: %v", err)
	}
	if red, green, blue := pagePixel(cover, 2, 2); red < 220 || red > 245 || green < 220 || green > 245 || blue < 220 || blue > 245 {
		t.Fatalf("cover corner = (%d,%d,%d), want the rendered page background", red, green, blue)
	}
	dark := 0
	for y := 0; y < config.Height; y += 2 {
		for x := 0; x < config.Width; x += 2 {
			if red, _, _ := pagePixel(cover, x, y); red < 90 {
				dark++
			}
		}
	}
	if dark < 100 {
		t.Fatalf("cover has %d dark pixels, so the page text was not rendered", dark)
	}
}

func TestExtractPDFFallsBackToEmbeddedImageWhenPageRendersBlank(t *testing.T) {
	document := unpaintedImagePDF(t)

	metadata, err := Extract(context.Background(), bytes.NewReader(document), int64(len(document)), "blank.pdf")
	if err != nil {
		t.Fatal(err)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(metadata.Cover))
	if err != nil {
		t.Fatalf("decode cover: %v", err)
	}
	if format != "jpeg" || config.Width != 120 || config.Height != 180 {
		t.Fatalf("cover = %s %dx%d, want the embedded jpeg 120x180", format, config.Width, config.Height)
	}
}

func TestBlankRenderedPage(t *testing.T) {
	blank := image.NewNRGBA(image.Rect(0, 0, 400, 600))
	if !blankRenderedPage(blank) {
		t.Fatal("uniform render must be reported as blank")
	}
	painted := image.NewNRGBA(image.Rect(0, 0, 400, 600))
	for y := 280; y < 320; y++ {
		for x := 160; x < 240; x++ {
			painted.SetNRGBA(x, y, color.NRGBA{R: 20, G: 20, B: 20, A: 255})
		}
	}
	if blankRenderedPage(painted) {
		t.Fatal("render with content must not be reported as blank")
	}
}

func TestExtractPDFAcceptsAbsentOptionalFields(t *testing.T) {
	data := makePDF(t, "")
	metadata, err := Extract(context.Background(), bytes.NewReader(data), int64(len(data)), "empty.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Title != "" || metadata.Description != nil || len(metadata.Authors) != 0 || len(metadata.Tags) != 0 {
		t.Fatalf("unexpected optional metadata: %#v", metadata)
	}
	if metadata.PageCount == nil || *metadata.PageCount != 1 {
		t.Fatalf("page count = %#v, want 1", metadata.PageCount)
	}
}

func TestExtractPDFRejectsMalformedAndEncryptedInputsWithoutMetadata(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want error
	}{
		{name: "malformed", data: []byte("%PDF-1.7\nnot a document"), want: extract.ErrInvalidInput},
		{name: "password-protected", data: encryptedPDF(t), want: extract.ErrUnsupportedFormat},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			metadata, err := Extract(context.Background(), bytes.NewReader(test.data), int64(len(test.data)), "book.pdf")
			if !errors.Is(err, test.want) {
				t.Fatalf("Extract() error = %v, want %v", err, test.want)
			}
			if !reflect.DeepEqual(metadata, extract.Metadata{}) {
				t.Fatalf("Extract() returned partial metadata %#v", metadata)
			}
		})
	}
}

func TestExtractPDFAcceptsOwnerPasswordOnlyEncryption(t *testing.T) {
	data := ownerPasswordOnlyPDF(t)
	if !bytes.Contains(data, []byte("/Encrypt")) {
		t.Fatal("fixture is not encrypted")
	}
	metadata, err := Extract(context.Background(), bytes.NewReader(data), int64(len(data)), "restricted.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Title != "Owner password only" {
		t.Fatalf("title = %q", metadata.Title)
	}
	if metadata.PageCount == nil || *metadata.PageCount != 1 {
		t.Fatalf("page count = %#v, want 1", metadata.PageCount)
	}
}

func TestExtractPDFRejectsOversizedInput(t *testing.T) {
	_, err := Extract(context.Background(), emptyReaderAt{}, extract.MaxCompressedInput+1, "large.pdf")
	if !errors.Is(err, extract.ErrTooLarge) {
		t.Fatalf("Extract() error = %v, want too large", err)
	}
}

func TestConfigurationDoesNotDependOnUserConfigDir(t *testing.T) {
	blocked := filepath.Join(t.TempDir(), "config-root")
	if err := os.WriteFile(blocked, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", blocked)
	t.Setenv("PDFCPU_CONFIG_ROOT", "")

	config := newConfiguration()
	if config == nil {
		t.Fatal("newConfiguration() returned nil")
	}
	if _, available := config.UserFontStore(); available {
		t.Fatal("PDF extraction must not depend on a user font directory")
	}
	if _, available := config.TrustedCertificateStore(); available {
		t.Fatal("PDF extraction must not depend on a trusted certificate directory")
	}
}

func TestRegisteredPDFExtraction(t *testing.T) {
	data := makePDF(t, `/Title (Registered PDF)`)
	registry := extract.NewRegistry(0)
	if err := Register(registry); err != nil {
		t.Fatal(err)
	}
	metadata, err := registry.Extract(context.Background(), bytes.NewReader(data), int64(len(data)), "book.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Title != "Registered PDF" {
		t.Fatalf("title = %q", metadata.Title)
	}
	if err := Register(registry); !errors.Is(err, extract.ErrInvalidInput) {
		t.Fatalf("duplicate Register() error = %v, want invalid input", err)
	}
}

func makePDF(t *testing.T, info string) []byte {
	t.Helper()
	objects := []string{
		`<< /Type /Catalog /Pages 2 0 R >>`,
		`<< /Type /Pages /Kids [3 0 R] /Count 1 >>`,
		`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << >> /Contents 4 0 R >>`,
		"<< /Length 0 >>\nstream\n\nendstream",
	}
	if strings.TrimSpace(info) != "" {
		objects = append(objects, "<< "+info+" >>")
	}
	var output bytes.Buffer
	output.WriteString("%PDF-1.7\n")
	offsets := make([]int, len(objects)+1)
	for index, object := range objects {
		offsets[index+1] = output.Len()
		fmt.Fprintf(&output, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	xrefOffset := output.Len()
	fmt.Fprintf(&output, "xref\n0 %d\n", len(offsets))
	output.WriteString("0000000000 65535 f \n")
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&output, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&output, "trailer\n<< /Size %d /Root 1 0 R", len(offsets))
	if len(objects) == 5 {
		output.WriteString(" /Info 5 0 R")
	}
	fmt.Fprintf(&output, " >>\nstartxref\n%d\n%%%%EOF\n", xrefOffset)
	return output.Bytes()
}

// imageCoverPDF builds a one-page scan-style PDF whose page is a single
// embedded JPEG.
func imageCoverPDF(t *testing.T) []byte {
	t.Helper()
	source := image.NewRGBA(image.Rect(0, 0, 120, 180))
	for index := range source.Pix {
		source.Pix[index] = uint8(index % 251)
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, source, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	var document bytes.Buffer
	if err := api.ImportImages(context.Background(), nil, &document, []io.Reader{bytes.NewReader(encoded.Bytes())}, nil, model.NewStatelessConfiguration()); err != nil {
		t.Fatalf("create image PDF: %v", err)
	}
	return document.Bytes()
}

// designedCoverPDF builds a cover whose title is vector text over a filled
// background, like a publisher-designed cover.
func designedCoverPDF() []byte {
	content := "q\n0.93 0.93 0.93 rg\n0 0 612 792 re\nf\nQ\n" +
		"BT\n/F1 48 Tf\n0 0 0 rg\n72 320 Td\n(Designed Cover) Tj\nET\n"
	return buildPDF(
		`<< /Type /Catalog /Pages 2 0 R >>`,
		`<< /Type /Pages /Kids [3 0 R] /Count 1 >>`,
		`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>`,
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content),
		`<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>`,
	)
}

// unpaintedImagePDF stores a JPEG the page never draws, so rendering page 1
// produces nothing while the image is still available to the fallback.
func unpaintedImagePDF(t *testing.T) []byte {
	t.Helper()
	source := image.NewRGBA(image.Rect(0, 0, 120, 180))
	for index := range source.Pix {
		source.Pix[index] = uint8(index % 251)
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, source, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	content := "q\nQ\n"
	image := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width 120 /Height 180 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n%sendstream", encoded.Len(), encoded.Bytes())
	return buildPDF(
		`<< /Type /Catalog /Pages 2 0 R >>`,
		`<< /Type /Pages /Kids [3 0 R] /Count 1 >>`,
		`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /XObject << /Im1 5 0 R >> >> /Contents 4 0 R >>`,
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content),
		image,
	)
}

func buildPDF(objects ...string) []byte {
	var output bytes.Buffer
	output.WriteString("%PDF-1.7\n")
	offsets := make([]int, len(objects))
	for index, object := range objects {
		offsets[index] = output.Len()
		fmt.Fprintf(&output, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	xrefOffset := output.Len()
	fmt.Fprintf(&output, "xref\n0 %d\n", len(objects)+1)
	output.WriteString("0000000000 65535 f \n")
	for _, offset := range offsets {
		fmt.Fprintf(&output, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&output, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xrefOffset)
	return output.Bytes()
}

func pagePixel(img image.Image, x, y int) (uint8, uint8, uint8) {
	red, green, blue, _ := img.At(x, y).RGBA()
	return uint8(red >> 8), uint8(green >> 8), uint8(blue >> 8)
}

func encryptedPDF(t *testing.T) []byte {
	t.Helper()
	config := model.NewStatelessConfiguration()
	config.UserPW = "reader password"
	config.OwnerPW = "owner password"
	var encrypted bytes.Buffer
	if err := api.Encrypt(context.Background(), bytes.NewReader(makePDF(t, `/Title (Encrypted)`)), &encrypted, config); err != nil {
		t.Fatalf("encrypt test PDF: %v", err)
	}
	return encrypted.Bytes()
}

func ownerPasswordOnlyPDF(t *testing.T) []byte {
	t.Helper()
	config := model.NewStatelessConfiguration()
	config.UserPW = ""
	config.OwnerPW = "owner password"
	var encrypted bytes.Buffer
	if err := api.Encrypt(context.Background(), bytes.NewReader(makePDF(t, `/Title (Owner password only)`)), &encrypted, config); err != nil {
		t.Fatalf("encrypt owner-password-only test PDF: %v", err)
	}
	return encrypted.Bytes()
}

func TestExtractPDFCountsBlankPages(t *testing.T) {
	data := blankPagesPDF(t)
	metadata, err := Extract(context.Background(), bytes.NewReader(data), int64(len(data)), "blank-pages.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.PageCount == nil || *metadata.PageCount != 3 {
		t.Fatalf("page count = %#v, want 3", metadata.PageCount)
	}
	if metadata.BlankPageCount != 1 {
		t.Fatalf("blank page count = %d, want 1", metadata.BlankPageCount)
	}
}

func TestExtractPDFCountsPagesWithoutContent(t *testing.T) {
	data := makePDF(t, "")
	metadata, err := Extract(context.Background(), bytes.NewReader(data), int64(len(data)), "empty.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.BlankPageCount != 1 {
		t.Fatalf("blank page count = %d, want 1", metadata.BlankPageCount)
	}
}

// blankPagesPDF builds a three-page document whose middle page only paints the
// white background rectangle of a Calibre-style broken conversion.
func blankPagesPDF(t *testing.T) []byte {
	t.Helper()
	contents := []string{
		"q 1 1 1 rg 0 0 612 792 re f Q BT /F1 12 Tf 72 720 Td (First) Tj ET",
		"q 1 1 1 rg 0 0 612 792 re f Q",
		"BT /F1 12 Tf 72 720 Td (Third) Tj ET",
	}
	page := func(contentsObject int, withFont bool) string {
		resources := "<< >>"
		if withFont {
			resources = "<< /Font << /F1 9 0 R >> >>"
		}
		return fmt.Sprintf(
			`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources %s /Contents %d 0 R >>`,
			resources, contentsObject,
		)
	}
	objects := []string{
		`<< /Type /Catalog /Pages 2 0 R >>`,
		`<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R] /Count 3 >>`,
		page(6, true),
		page(7, false),
		page(8, true),
		"", "", "",
		`<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>`,
	}
	for index, body := range contents {
		objects[5+index] = fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(body), body)
	}
	var output bytes.Buffer
	output.WriteString("%PDF-1.7\n")
	offsets := make([]int, len(objects)+1)
	for index, object := range objects {
		offsets[index+1] = output.Len()
		fmt.Fprintf(&output, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	xrefOffset := output.Len()
	fmt.Fprintf(&output, "xref\n0 %d\n", len(offsets))
	output.WriteString("0000000000 65535 f \n")
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&output, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&output, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xrefOffset)
	return output.Bytes()
}

type emptyReaderAt struct{}

func (emptyReaderAt) ReadAt([]byte, int64) (int, error) {
	return 0, errors.New("unexpected read")
}
