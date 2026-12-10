package catalog

import (
	"context"
	"errors"
	"testing"
)

func TestPersonalLibraryIsPrivateToItsOwner(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	owner := Viewer{UserID: 2}
	other := Viewer{UserID: 3}

	id, err := fixture.service.EnsurePersonalLibrary(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	again, err := fixture.service.EnsurePersonalLibrary(ctx, owner.UserID)
	if err != nil || again != id {
		t.Fatalf("EnsurePersonalLibrary idempotence = (%d, %v), want %d", again, err, id)
	}
	if role, err := fixture.service.LibraryRole(ctx, owner, id); err != nil || role != LibraryRoleOwner {
		t.Fatalf("personal owner role = %q, %v", role, err)
	}
	for _, viewer := range []Viewer{admin, other} {
		if _, err := fixture.service.LibraryRole(ctx, viewer, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("personal library role for user %d = %v, want ErrNotFound", viewer.UserID, err)
		}
		if _, err := fixture.service.GetLibrary(ctx, viewer, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetLibrary for user %d = %v, want ErrNotFound", viewer.UserID, err)
		}
	}

	library, err := fixture.service.GetLibrary(ctx, owner, id)
	if err != nil {
		t.Fatal(err)
	}
	if library.Kind != "personal" || !library.Personal {
		t.Fatalf("personal library DTO = %+v", library)
	}

	adminPage, err := fixture.service.ListLibraries(ctx, admin, PageOptions{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range adminPage.Items {
		if item.ID == id {
			t.Fatalf("admin list exposed personal library %d", id)
		}
	}
	ownerPage, err := fixture.service.ListLibraries(ctx, owner, PageOptions{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range ownerPage.Items {
		if item.ID == id {
			found = item.Kind == "personal" && item.Personal
		}
	}
	if !found {
		t.Fatalf("owner list did not expose personal library %d: %+v", id, ownerPage.Items)
	}
}
