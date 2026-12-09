package catalog

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"sync"
	"testing"

	"pandalibrary/internal/covers"
)

func testCoverPNG(t *testing.T, fill color.RGBA) []byte {
	t.Helper()
	picture := image.NewRGBA(image.Rect(0, 0, 24, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 24; x++ {
			picture.SetRGBA(x, y, fill)
		}
	}
	var result bytes.Buffer
	if err := png.Encode(&result, picture); err != nil {
		t.Fatal(err)
	}
	return result.Bytes()
}

func TestCoverPublicationRollbackAndConcurrentUploads(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	first := testCoverPNG(t, color.RGBA{R: 220, G: 20, B: 30, A: 255})
	second := testCoverPNG(t, color.RGBA{R: 30, G: 20, B: 220, A: 255})
	normalizedFirst, err := covers.Normalize(first)
	if err != nil {
		t.Fatal(err)
	}
	normalizedSecond, err := covers.Normalize(second)
	if err != nil {
		t.Fatal(err)
	}
	var previousHash string
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT cover_sha256 FROM books WHERE id = 101`).Scan(&previousHash); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		CREATE TRIGGER fail_cover_update BEFORE UPDATE OF cover_sha256 ON books
		WHEN OLD.id = 101 BEGIN SELECT RAISE(ABORT, 'forced cover failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.UpdateCover(ctx, admin, 101, "upload", first); err == nil || !strings.Contains(err.Error(), "forced cover failure") {
		t.Fatalf("injected cover error = %v", err)
	}
	var storedHash string
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT cover_sha256 FROM books WHERE id = 101`).Scan(&storedHash); err != nil || storedHash != previousHash {
		t.Fatalf("cover after rollback = %q, %v; want %q", storedHash, err, previousHash)
	}
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM book_field_sources WHERE book_id = 101 AND field = 'cover'`, 0)
	for _, thumbnail := range []bool{false, true} {
		file, err := fixture.store.OpenCover(normalizedFirst.FullSHA256, thumbnail)
		if err != nil {
			t.Fatalf("published blob after rollback: %v", err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `DROP TRIGGER fail_cover_update`); err != nil {
		t.Fatal(err)
	}
	const workers = 8
	results := make(chan error, workers)
	var wait sync.WaitGroup
	for index := range workers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			content := first
			if index%2 != 0 {
				content = second
			}
			_, err := fixture.service.UpdateCover(ctx, admin, 101, "upload", content)
			results <- err
		}()
	}
	wait.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Errorf("concurrent cover update: %v", err)
		}
	}
	var source string
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT cover_sha256, cover_source FROM books WHERE id = 101`).
		Scan(&storedHash, &source); err != nil {
		t.Fatal(err)
	}
	if storedHash != normalizedFirst.FullSHA256 && storedHash != normalizedSecond.FullSHA256 || source != "upload" {
		t.Fatalf("committed cover = %q, %q", storedHash, source)
	}
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM book_field_sources
		WHERE book_id = 101 AND field = 'cover' AND source = 'manual' AND chosen_by = 1`, 1)
	for _, hash := range []string{normalizedFirst.FullSHA256, normalizedSecond.FullSHA256} {
		for _, thumbnail := range []bool{false, true} {
			file, err := fixture.store.OpenCover(hash, thumbnail)
			if err != nil {
				t.Fatalf("missing concurrent upload variant: %v", err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestHiddenPersonalBookAccessFollowsPrivateShelfUnlock(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	locked := Viewer{UserID: 2}
	unlocked := Viewer{UserID: 2, PrivateShelfUnlocked: true}
	personal, err := fixture.service.EnsurePersonalLibrary(ctx, locked.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.Exec(`UPDATE books SET library_id = ?, owner_id = 2, visibility = 'private' WHERE id = 101`,
		personal); err != nil {
		t.Fatal(err)
	}
	hideBook(t, fixture, locked.UserID, 101, 1)
	var version string
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT sha256 FROM book_files WHERE id = 201`).Scan(&version); err != nil {
		t.Fatal(err)
	}

	if err := fixture.service.CheckVisible(ctx, locked, 101); !errors.Is(err, ErrNotFound) {
		t.Fatalf("locked CheckVisible = %v, want ErrNotFound", err)
	}
	if _, err := fixture.service.OpenCover(ctx, locked, 101, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("locked OpenCover = %v, want ErrNotFound", err)
	}
	if _, err := fixture.service.OpenBookFile(ctx, locked, 101, 201, version); !errors.Is(err, ErrNotFound) {
		t.Fatalf("locked OpenBookFile = %v, want ErrNotFound", err)
	}

	if err := fixture.service.CheckVisible(ctx, unlocked, 101); err != nil {
		t.Fatalf("unlocked CheckVisible: %v", err)
	}
	cover, err := fixture.service.OpenCover(ctx, unlocked, 101, false)
	if err != nil {
		t.Fatalf("unlocked OpenCover: %v", err)
	}
	_ = cover.File.Close()
	content, err := fixture.service.OpenBookFile(ctx, unlocked, 101, 201, version)
	if err != nil {
		t.Fatalf("unlocked OpenBookFile: %v", err)
	}
	_ = content.File.Close()

	unlockedKey := bookFileCacheKey{
		userID: unlocked.UserID, isAdmin: unlocked.IsAdmin, privateShelfUnlocked: true,
		bookID: 101, fileID: 201, version: version,
	}
	if _, ok := fixture.service.getCachedBookFile(unlockedKey); !ok {
		t.Fatal("expected an unlocked-session file cache entry")
	}
	lockedKey := bookFileCacheKey{
		userID: locked.UserID, isAdmin: locked.IsAdmin,
		bookID: 101, fileID: 201, version: version,
	}
	if _, ok := fixture.service.getCachedBookFile(lockedKey); ok {
		t.Fatal("locked session must not share the unlocked cache entry")
	}
	if _, err := fixture.service.OpenBookFile(ctx, locked, 101, 201, version); !errors.Is(err, ErrNotFound) {
		t.Fatalf("relocked OpenBookFile = %v, want ErrNotFound", err)
	}
	if _, ok := fixture.service.getCachedBookFile(lockedKey); ok {
		t.Fatal("locked OpenBookFile must not cache a hidden book file")
	}
}

func TestOpenBookFileVersionCacheAndInvalidation(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	reader := Viewer{UserID: 2}
	personal, err := fixture.service.EnsurePersonalLibrary(ctx, reader.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.Exec(`UPDATE books SET library_id = ?, owner_id = 2, visibility = 'private' WHERE id = 101`,
		personal); err != nil {
		t.Fatal(err)
	}
	var version string
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT sha256 FROM book_files WHERE id = 201`).Scan(&version); err != nil {
		t.Fatal(err)
	}

	first, err := fixture.service.OpenBookFile(ctx, reader, 101, 201, version)
	if err != nil {
		t.Fatalf("first OpenBookFile: %v", err)
	}
	_ = first.File.Close()
	if !first.Immutable || first.ETag != version {
		t.Fatalf("unexpected content metadata: %+v", first)
	}

	key := bookFileCacheKey{
		userID: reader.UserID, isAdmin: reader.IsAdmin,
		bookID: 101, fileID: 201, version: version,
	}
	if _, ok := fixture.service.getCachedBookFile(key); !ok {
		t.Fatal("expected versioned book file entry to be cached")
	}

	second, err := fixture.service.OpenBookFile(ctx, reader, 101, 201, version)
	if err != nil {
		t.Fatalf("cached OpenBookFile: %v", err)
	}
	_ = second.File.Close()

	if err := fixture.service.SetHidden(ctx, reader, 101, true); err != nil {
		t.Fatalf("SetHidden: %v", err)
	}
	if _, ok := fixture.service.getCachedBookFile(key); ok {
		t.Fatal("expected cache to be invalidated after SetHidden")
	}
	if _, err := fixture.service.OpenBookFile(ctx, reader, 101, 201, version); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after hide, got %v", err)
	}
}
