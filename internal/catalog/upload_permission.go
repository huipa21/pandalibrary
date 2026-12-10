package catalog

import (
	"context"
)

// CanUploadPublicLibrary reports whether viewer may upload into the shared
// public library. Every signed-in user may submit; submissions from
// non-administrators wait for review in the Uploads queue.
func (s *Service) CanUploadPublicLibrary(ctx context.Context, viewer Viewer) (bool, error) {
	if err := checkViewer(viewer); err != nil {
		return false, err
	}
	return true, nil
}
