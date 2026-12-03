package wordbooks

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"image/jpeg"
	"strings"

	"pandalibrary/internal/catalog"
)

const (
	// Covers are cropped and compressed by the client before upload.
	MaxCoverImageBytes = 600 * 1024
	coverImagePrefix   = "data:image/jpeg;base64,"
)

// CoverImage returns the decoded JPEG cover of the user's wordbook. The wordbook
// row may be soft-deleted: a trashed wordbook still shows the cover it had, so no
// deleted_at filter applies. A missing wordbook, an absent image or a stored
// value that is not the known data URL shape all read as a missing cover.
func (s *Service) CoverImage(ctx context.Context, userID, id int64) ([]byte, error) {
	var image string
	err := s.writer.QueryRowContext(ctx,
		`SELECT COALESCE(cover_image, '') FROM wordbooks WHERE user_id = ? AND id = ?`, userID, id).Scan(&image)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, catalog.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	encoded, ok := strings.CutPrefix(image, coverImagePrefix)
	if !ok {
		return nil, catalog.ErrNotFound
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, catalog.ErrNotFound
	}
	return data, nil
}

// Empty color and image select the automatic palette and generated cover.
func validateCover(color, image string) error {
	switch color {
	case "", "navy", "forest", "ochre", "khaki", "rust", "taupe", "burgundy", "slate-teal",
		"crimson", "coral", "orange", "amber", "olive", "emerald", "turquoise", "sky", "cobalt", "violet", "plum", "charcoal":
	default:
		return invalid("cover_color must be empty or a supported palette color")
	}
	if image == "" {
		return nil
	}
	if !strings.HasPrefix(image, coverImagePrefix) {
		return invalid("cover_image must be a data:image/jpeg;base64 URL")
	}
	encoded := strings.TrimPrefix(image, coverImagePrefix)
	if len(encoded) > base64.StdEncoding.EncodedLen(MaxCoverImageBytes) {
		return invalid("cover_image must not exceed 600 KiB decoded")
	}
	data, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(data) == 0 || base64.StdEncoding.EncodeToString(data) != encoded {
		return invalid("cover_image must contain valid standard base64")
	}
	if len(data) > MaxCoverImageBytes {
		return invalid("cover_image must not exceed 600 KiB decoded")
	}
	// Inspect dimensions before decoding pixels to bound image allocations.
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width != 600 || config.Height != 900 {
		return invalid("cover_image must be a JPEG exactly 600x900 pixels")
	}
	if _, err := jpeg.Decode(bytes.NewReader(data)); err != nil {
		return invalid("cover_image must contain a complete valid JPEG")
	}
	return nil
}
