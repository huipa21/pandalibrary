package storage

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"pandalibrary/internal/db"
	"pandalibrary/internal/db/migrations"
)

type storageFixture struct {
	service   *Service
	databases *db.DB
	dataDir   string
}

func newStorageFixture(t *testing.T) storageFixture {
	t.Helper()
	root := t.TempDir()
	databasePath := filepath.Join(root, "test.db")
	databases, err := db.Open(context.Background(), databasePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := databases.Close(); err != nil {
			t.Error(err)
		}
	})
	runner, err := migrations.NewRunner(databases.Writer, databasePath, migrations.Files(), migrations.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	for _, statement := range []string{
		`INSERT INTO users (id,username,password_hash,role,locale,created_at,updated_at) VALUES
			(1,'admin','test','admin','en',1,1),
			(2,'reader','test','user','en',1,1),
			(3,'other','test','user','en',1,1)`,
		`INSERT INTO libraries (id,name,slug,kind,personal_owner_id,created_at,updated_at) VALUES
			(1,'Public','public','public',NULL,1,1),
			(2,'Reader Shelf','personal-2','personal',2,1,1),
			(3,'Other Shelf','personal-3','personal',3,1,1)`,
		`INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,created_at,updated_at,deleted_at) VALUES
			(1,1,'Book One','Book One',NULL,'library',1,1,NULL),
			(2,1,'Book Two','Book Two',NULL,'library',1,1,NULL),
			(3,2,'Reader Active','Reader Active',2,'private',1,1,NULL),
			(4,2,'Reader Trashed','Reader Trashed',2,'private',1,1,2),
			(5,3,'Other Active','Other Active',3,'private',1,1,NULL)`,
	} {
		mustExec(t, databases, statement)
	}

	shaA := strings.Repeat("a", 64)
	shaB := strings.Repeat("b", 64)
	shaC := strings.Repeat("c", 64)
	shaD := strings.Repeat("d", 64)
	shaE := strings.Repeat("e", 64)
	shaF := strings.Repeat("f", 64)
	fileSeeds := []struct {
		id       int64
		bookID   int64
		sha      string
		format   string
		size     int64
		filename string
		deleted  any
	}{
		{1, 1, shaA, "epub", 1000, "one.epub", nil},
		{2, 1, shaB, "pdf", 2000, "one.pdf", nil},
		{3, 2, shaA, "epub", 500, "two.epub", nil},
		{4, 3, shaD, "epub", 3000, "reader.epub", nil},
		{5, 4, shaE, "pdf", 4000, "trashed.pdf", int64(2)},
		{6, 5, shaF, "mobi", 5000, "other.mobi", nil},
	}
	for _, file := range fileSeeds {
		mustExec(t, databases,
			`INSERT INTO book_files (id,book_id,sha256,format,size_bytes,original_filename,created_at,deleted_at)
			 VALUES (?,?,?,?,?,?,1,?)`,
			file.id, file.bookID, file.sha, file.format, file.size, file.filename, file.deleted)
	}

	heapSeeds := []struct {
		id         int64
		relPath    string
		fileName   string
		size       int64
		sha        string
		format     string
		visibility string
		addedBy    int64
	}{
		{1, "private/reader-a.epub", "reader-a.epub", 100, shaA, "epub", "private", 2},
		{2, "private/reader-b.epub", "reader-b.epub", 200, shaB, "epub", "private", 2},
		{3, "private/other.epub", "other.epub", 400, shaC, "epub", "private", 3},
		{4, "library/shared.epub", "shared.epub", 999, shaD, "epub", "library", 2},
	}
	for _, item := range heapSeeds {
		mustExec(t, databases,
			`INSERT INTO bookheap_items (id,rel_path,file_name,size_bytes,mtime_ns,sha256,format,title,source,visibility,added_by,created_at,updated_at)
			 VALUES (?,?,?,?,0,?,?,?,'scan',?,?,1,1)`,
			item.id, item.relPath, item.fileName, item.size, item.sha, item.format, item.fileName, item.visibility, item.addedBy)
	}

	dataDir := t.TempDir()
	for _, directory := range []string{"files", "covers", "assets"} {
		if err := os.MkdirAll(filepath.Join(dataDir, directory), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dataDir, "files", "one.epub"), make([]byte, 10), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "covers", "two.jpg"), make([]byte, 20), 0o600); err != nil {
		t.Fatal(err)
	}

	service, err := NewService(databases.Writer, databases.Reader, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	return storageFixture{service: service, databases: databases, dataDir: dataDir}
}

func mustExec(t *testing.T, databases *db.DB, statement string, args ...any) {
	t.Helper()
	if _, err := databases.Writer.Exec(statement, args...); err != nil {
		t.Fatalf("seed database: %v", err)
	}
}

func putLimits(t *testing.T, fixture storageFixture, limits Limits) {
	t.Helper()
	if _, err := fixture.service.PutLimits(context.Background(), 1, limits); err != nil {
		t.Fatalf("put limits %+v: %v", limits, err)
	}
}

func checkPersonal(t *testing.T, fixture storageFixture, userID, libraryID, addBooks, addFiles, addBytes int64) error {
	t.Helper()
	return db.WithTx(context.Background(), fixture.databases.Writer, func(tx *sql.Tx) error {
		return fixture.service.CheckPersonal(context.Background(), tx, userID, libraryID, addBooks, addFiles, addBytes)
	})
}

func TestStorageLimits(t *testing.T) {
	fixture := newStorageFixture(t)
	ctx := context.Background()

	limits, err := fixture.service.GetLimits(ctx)
	if err != nil || limits != DefaultLimits() {
		t.Fatalf("default limits = %+v, %v", limits, err)
	}

	if _, err := fixture.service.PutLimits(ctx, 2, Limits{MaxBooks: 5}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin put = %v, want ErrForbidden", err)
	}
	if _, err := fixture.service.PutLimits(ctx, 99, Limits{MaxBooks: 5}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unknown user put = %v, want ErrForbidden", err)
	}

	for _, invalid := range []Limits{
		{MaxBooks: -1},
		{MaxFiles: -1},
		{MaxBytes: -1},
		{MaxBooks: maxLimitsBooks + 1},
		{MaxFiles: maxLimitsFiles + 1},
		{MaxBytes: maxLimitsBytes + 1},
	} {
		if _, err := fixture.service.PutLimits(ctx, 1, invalid); !errors.Is(err, ErrInvalidLimits) {
			t.Fatalf("put %+v = %v, want ErrInvalidLimits", invalid, err)
		}
	}

	for _, raw := range []string{
		`[]`,
		`{"version":2,"max_books":5}`,
		`{"version":1,"max_books":-1}`,
	} {
		mustExec(t, fixture.databases, `UPDATE server_settings SET value = ? WHERE key = ?`, raw, LimitsSettingsKey)
		limits, err := fixture.service.GetLimits(ctx)
		if err != nil || limits != DefaultLimits() {
			t.Fatalf("stored %s limits = %+v, %v", raw, limits, err)
		}
	}

	want := Limits{Version: LimitsVersion, MaxBooks: 7, MaxFiles: 3, MaxBytes: 2048}
	saved, err := fixture.service.PutLimits(ctx, 1, Limits{Version: 9, MaxBooks: 7, MaxFiles: 3, MaxBytes: 2048})
	if err != nil || saved != want {
		t.Fatalf("saved limits = %+v, %v; want %+v", saved, err, want)
	}
	persisted, err := fixture.service.GetLimits(ctx)
	if err != nil || persisted != want {
		t.Fatalf("persisted limits = %+v, %v; want %+v", persisted, err, want)
	}
}

func TestStorageUsageForUser(t *testing.T) {
	fixture := newStorageFixture(t)
	usage, err := fixture.service.UsageForUser(context.Background(), 2)
	if err != nil {
		t.Fatal(err)
	}
	want := Usage{
		Books: 2, Files: 2, Bytes: 7000,
		TrashedBooks: 1, TrashedFiles: 1, TrashedBytes: 4000,
		StagingFiles: 2, StagingBytes: 300,
		TotalFiles: 4, TotalBytes: 7300,
	}
	if usage != want {
		t.Fatalf("usage = %+v, want %+v", usage, want)
	}
	if _, err := fixture.service.UsageForUser(context.Background(), 0); !errors.Is(err, ErrForbidden) {
		t.Fatalf("zero user usage = %v, want ErrForbidden", err)
	}
}

func TestStorageCheckPersonal(t *testing.T) {
	fixture := newStorageFixture(t)

	t.Run("books", func(t *testing.T) {
		putLimits(t, fixture, Limits{MaxBooks: 2})
		err := checkPersonal(t, fixture, 2, 2, 1, 0, 0)
		var quota *QuotaError
		if !errors.As(err, &quota) || quota.Resource != "books" || quota.Limit != 2 || quota.Used != 2 || quota.Requested != 1 {
			t.Fatalf("books quota = %+v, %v", quota, err)
		}
	})

	t.Run("files include staging", func(t *testing.T) {
		putLimits(t, fixture, Limits{MaxFiles: 2})
		err := checkPersonal(t, fixture, 2, 2, 0, 0, 0)
		var quota *QuotaError
		if !errors.As(err, &quota) || quota.Resource != "files" || quota.Limit != 2 || quota.Used != 4 || quota.Requested != 0 {
			t.Fatalf("files quota = %+v, %v", quota, err)
		}
	})

	t.Run("bytes include staging", func(t *testing.T) {
		putLimits(t, fixture, Limits{MaxBytes: 7000})
		err := checkPersonal(t, fixture, 2, 2, 0, 0, 0)
		var quota *QuotaError
		if !errors.As(err, &quota) || quota.Resource != "bytes" || quota.Limit != 7000 || quota.Used != 7300 || quota.Requested != 0 {
			t.Fatalf("bytes quota = %+v, %v", quota, err)
		}
	})

	t.Run("unlimited", func(t *testing.T) {
		putLimits(t, fixture, Limits{})
		if err := checkPersonal(t, fixture, 2, 2, 1000, 1000, 1000); err != nil {
			t.Fatalf("unlimited check = %v", err)
		}
	})

	t.Run("admin exempt", func(t *testing.T) {
		putLimits(t, fixture, Limits{MaxBooks: 1, MaxFiles: 1, MaxBytes: 1})
		if err := checkPersonal(t, fixture, 1, 2, 100, 100, 100); err != nil {
			t.Fatalf("admin check = %v", err)
		}
	})

	t.Run("foreign library", func(t *testing.T) {
		putLimits(t, fixture, Limits{})
		for _, libraryID := range []int64{1, 3} {
			if err := checkPersonal(t, fixture, 2, libraryID, 0, 0, 0); !errors.Is(err, ErrForbidden) {
				t.Fatalf("library %d check = %v, want ErrForbidden", libraryID, err)
			}
		}
		if err := checkPersonal(t, fixture, 99, 2, 0, 0, 0); !errors.Is(err, ErrForbidden) {
			t.Fatalf("unknown user check = %v, want ErrForbidden", err)
		}
	})

	t.Run("negative delta", func(t *testing.T) {
		if err := checkPersonal(t, fixture, 2, 2, -1, 0, 0); !errors.Is(err, ErrInvalidLimits) {
			t.Fatalf("negative check = %v, want ErrInvalidLimits", err)
		}
	})
}

func TestStorageTrashedIncludesDeletedBooks(t *testing.T) {
	fixture := newStorageFixture(t)
	// A normally deleted book only stamps books.deleted_at; its file row stays live.
	mustExec(t, fixture.databases,
		`INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,created_at,updated_at,deleted_at)
		 VALUES (6,2,'Reader Deleted','Reader Deleted',2,'private',1,1,3)`)
	mustExec(t, fixture.databases,
		`INSERT INTO book_files (id,book_id,sha256,format,size_bytes,original_filename,created_at,deleted_at)
		 VALUES (7,6,?,'epub',6000,'deleted.epub',1,NULL)`, strings.Repeat("g", 64))

	ctx := context.Background()
	usage, err := fixture.service.UsageForUser(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if usage.TrashedFiles != 2 || usage.TrashedBytes != 10000 {
		t.Fatalf("usage trashed = %d files, %d bytes; want 2, 10000", usage.TrashedFiles, usage.TrashedBytes)
	}

	report, err := fixture.service.Report(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if report.Totals.TrashedFiles != 2 || report.Totals.TrashedBytes != 10000 {
		t.Fatalf("totals trashed = %d files, %d bytes; want 2, 10000", report.Totals.TrashedFiles, report.Totals.TrashedBytes)
	}
	for _, library := range report.Libraries {
		if library.ID != 2 {
			continue
		}
		if library.TrashedFiles != 2 || library.TrashedBytes != 10000 {
			t.Fatalf("library 2 trashed = %d files, %d bytes; want 2, 10000", library.TrashedFiles, library.TrashedBytes)
		}
		return
	}
	t.Fatal("library 2 missing from report")
}

func TestStorageReport(t *testing.T) {
	fixture := newStorageFixture(t)
	report, err := fixture.service.Report(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Libraries) != 3 {
		t.Fatalf("libraries = %+v", report.Libraries)
	}
	libraries := make(map[int64]LibraryUsage, len(report.Libraries))
	for _, library := range report.Libraries {
		libraries[library.ID] = library
	}
	if libraries[1].OwnerID != nil || libraries[1].OwnerUsername != nil {
		t.Fatalf("public owner = %+v", libraries[1])
	}
	if libraries[2].OwnerID == nil || *libraries[2].OwnerID != 2 ||
		libraries[2].OwnerUsername == nil || *libraries[2].OwnerUsername != "reader" {
		t.Fatalf("personal owner = %+v", libraries[2])
	}
	wantFormats := map[int64][]FormatUsage{
		1: {{Format: "epub", Files: 2, Bytes: 1500}, {Format: "pdf", Files: 1, Bytes: 2000}},
		2: {{Format: "epub", Files: 1, Bytes: 3000}, {Format: "pdf", Files: 1, Bytes: 4000}},
		3: {{Format: "mobi", Files: 1, Bytes: 5000}},
	}
	for libraryID, want := range wantFormats {
		if !reflect.DeepEqual(libraries[libraryID].Formats, want) {
			t.Fatalf("library %d formats = %+v, want %+v", libraryID, libraries[libraryID].Formats, want)
		}
	}
	wantTotals := Totals{
		Libraries: 3, Books: 5, Files: 6, Bytes: 15500, PhysicalBytes: 15000,
		TrashedBooks: 1, TrashedFiles: 1, TrashedBytes: 4000,
		StagingFiles: 3, StagingBytes: 700,
	}
	if report.Totals != wantTotals {
		t.Fatalf("totals = %+v, want %+v", report.Totals, wantTotals)
	}
	if report.PublicHeap != (HeapUsage{Items: 1, Bytes: 999}) {
		t.Fatalf("public heap = %+v", report.PublicHeap)
	}
	privateHeap := make(map[int64]PrivateHeapUsage, len(report.PrivateHeap))
	for _, heap := range report.PrivateHeap {
		privateHeap[heap.UserID] = heap
	}
	if privateHeap[2] != (PrivateHeapUsage{UserID: 2, Username: "reader", Items: 2, Bytes: 300}) ||
		privateHeap[3] != (PrivateHeapUsage{UserID: 3, Username: "other", Items: 1, Bytes: 400}) {
		t.Fatalf("private heap = %+v", report.PrivateHeap)
	}
	if report.Disk == nil || *report.Disk != (DiskUsage{Files: 2, Bytes: 30}) {
		t.Fatalf("disk = %+v", report.Disk)
	}

	empty, err := NewService(fixture.databases.Writer, fixture.databases.Reader, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	emptyReport, err := empty.Report(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if emptyReport.Disk != nil {
		t.Fatalf("missing disk directories = %+v, want nil", emptyReport.Disk)
	}
}
