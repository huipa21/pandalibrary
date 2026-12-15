package cloud

import (
	"errors"
	"io/fs"
	"net/url"
	"path"
	"strings"
)

var (
	// ErrInvalidRef rejects a reference that could escape the configured base URL.
	ErrInvalidRef = errors.New("invalid cloud reference")
	// ErrNotFound reports a missing object on the bridge.
	ErrNotFound = errors.New("cloud object not found")
	// ErrHeadUnsupported reports a bridge without HEAD support; uploads then
	// rely on the PUT status alone.
	ErrHeadUnsupported = errors.New("cloud target does not support HEAD")
	// ErrNoCopy reports that no enabled target holds a verified copy.
	ErrNoCopy = errors.New("no verified cloud copy")
	// ErrMismatch reports content that does not match the catalog digest.
	ErrMismatch = errors.New("cloud copy does not match the catalog")
	// ErrTooLarge reports an object beyond the target's per-object limit.
	ErrTooLarge = errors.New("object exceeds the target size limit")
)

// cleanRef is the single sanitization chokepoint for every path the backup
// pipeline hands to a bridge. It accepts only a clean, relative, slash-separated
// reference, so the result can never contain ".." segments, a leading slash, an
// empty element, or a dot segment, and appending it to the base URL is always
// contained.
func cleanRef(ref string) (string, error) {
	if ref == "" || ref == "." || !fs.ValidPath(ref) {
		return "", ErrInvalidRef
	}
	cleaned := path.Clean(ref)
	if cleaned != ref || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", ErrInvalidRef
	}
	return cleaned, nil
}

// remoteURL joins a data-dir-relative path onto the bridge base URL. The
// reference is validated by cleanRef first, so traversal is impossible and the
// result always stays under the configured base.
func remoteURL(base *url.URL, ref string) (*url.URL, error) {
	if base == nil || base.Host == "" {
		return nil, ErrInvalidRef
	}
	clean, err := cleanRef(ref)
	if err != nil {
		return nil, err
	}
	basePath := strings.TrimSuffix(base.Path, "/")
	joined := basePath + "/" + clean
	if !strings.HasPrefix(joined, basePath+"/") {
		return nil, ErrInvalidRef
	}
	target := *base
	target.Path = joined
	target.RawPath = ""
	target.RawQuery = ""
	target.Fragment = ""
	target.User = nil
	return &target, nil
}
