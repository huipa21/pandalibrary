package catalog

import (
	"context"
	"errors"
	"testing"
)

func TestListHiddenBooksRequiresUnlockedViewer(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	if _, err := fixture.service.ListHiddenBooks(ctx, Viewer{UserID: 2}, PageOptions{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("locked hidden list = %v", err)
	}
	if _, err := fixture.service.ListHiddenBooks(ctx, Viewer{UserID: 2, PrivateShelfUnlocked: true}, PageOptions{}); err != nil {
		t.Fatalf("unlocked hidden list = %v", err)
	}
}
