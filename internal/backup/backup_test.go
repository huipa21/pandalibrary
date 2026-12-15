package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"pandalibrary/internal/config"
	"pandalibrary/internal/db"
	"pandalibrary/internal/db/migrations"
)

func testDirectory(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(".", ".backup-test-")
	if err != nil {
		t.Fatal(err)
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

func fixture(t *testing.T) (*Service, *db.DB) {
	t.Helper()
	parent := testDirectory(t)
	cfg := config.Config{
		DataDir: filepath.Join(parent, "data #100% '书籍'"), DropDir: filepath.Join(parent, "external-drop"),
		BookheapDir: filepath.Join(parent, "external-heap"),
	}
	service, err := New(cfg, nil, &sync.RWMutex{})
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range service.Dirs {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	databases, err := db.Open(context.Background(), filepath.Join(cfg.DataDir, "pandalibrary.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := databases.Close(); err != nil {
			t.Error(err)
		}
	})
	runner, err := migrations.NewRunner(databases.Writer, filepath.Join(cfg.DataDir, "pandalibrary.db"), migrations.Files(), migrations.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	service.Writer = databases.Writer
	return service, databases
}

func write(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

const testPassphrase = "correct horse battery staple"

func TestFullBackupRoundTripAndOfflineReplacement(t *testing.T) {
	s, databases := fixture(t)
	ctx := context.Background()
	if _, err := databases.Writer.Exec(`INSERT INTO users (username,password_hash,role,locale,created_at,updated_at) VALUES ('original','hash','admin','en',1,1)`); err != nil {
		t.Fatal(err)
	}
	book := []byte("original book bytes")
	bookSum := sha256.Sum256(book)
	bookHash := hex.EncodeToString(bookSum[:])
	bookRel := "files/" + bookHash[:2] + "/" + bookHash + ".epub"
	write(t, filepath.Join(s.DataDir, filepath.FromSlash(bookRel)), string(book))
	cover := []byte("original cover bytes")
	coverSum := sha256.Sum256(cover)
	coverHash := hex.EncodeToString(coverSum[:])
	coverRel := "covers/" + coverHash[:2] + "/" + coverHash + ".jpg"
	write(t, filepath.Join(s.DataDir, filepath.FromSlash(coverRel)), string(cover))
	if _, err := databases.Writer.Exec(`
		INSERT INTO libraries (id, name, slug, created_at, updated_at) VALUES (1, 'Main', 'main', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := databases.Writer.Exec(`
		INSERT INTO books (id, library_id, title, sort_title, cover_sha256, created_at, updated_at)
			VALUES (1, 1, 'Book', 'Book', ?, 1, 1)`, coverHash); err != nil {
		t.Fatal(err)
	}
	if _, err := databases.Writer.Exec(`
		INSERT INTO book_files (book_id, sha256, format, size_bytes, original_filename, created_at, is_default)
			VALUES (1, ?, 'epub', ?, 'book.epub', 1, 1)`, bookHash, len(book)); err != nil {
		t.Fatal(err)
	}
	for _, root := range roots {
		write(t, filepath.Join(s.Dirs[root], "nested", "content"), "original-"+root)
	}
	write(t, filepath.Join(s.directory(), "keep.txt"), "preserve backups")
	write(t, filepath.Join(s.directory(), ".create-stale", "pandalibrary.db"), "abandoned backup snapshot")
	info, err := s.Create(ctx, testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Encrypted || !strings.HasSuffix(info.Name, EncryptedSuffix) || info.Set == "" {
		t.Fatalf("backup identity is wrong: %+v", info)
	}
	if info.Media == nil || info.Media.Entries == 0 || info.Media.Bytes == 0 || info.Media.Parts < 1 {
		t.Fatalf("media summary missing: %+v", info.Media)
	}
	// The encrypted archive carries the database only; media lives in the tree.
	seen := archiveEntries(t, s, info.Name, testPassphrase)
	if len(seen) != 2 || !seen["pandalibrary.db"] || !seen["manifest.json"] {
		t.Fatalf("archive entries = %v", seen)
	}
	liveBook, err := os.Stat(filepath.Join(s.DataDir, filepath.FromSlash(bookRel)))
	if err != nil {
		t.Fatal(err)
	}
	treeBook, err := os.Stat(filepath.Join(s.setDirectory(info.Set), filepath.FromSlash(bookRel)))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(liveBook, treeBook) {
		t.Fatal("snapshot media is not hardlinked to the live blob")
	}
	if _, err := databases.Writer.Exec(`UPDATE users SET username='changed'`); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.DataDir, filepath.FromSlash(bookRel))); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.DataDir, filepath.FromSlash(coverRel))); err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(s.Dirs["files"], "extra")
	write(t, extra, "survives merge restore")
	saved, err := s.Open(info.Name)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Stage(ctx, saved, testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	if err := saved.Close(); err != nil {
		t.Fatal(err)
	}
	if result.Kind != "database" || result.Set != info.Set || result.Missing != 0 || result.Total != 2 {
		t.Fatalf("stage result = %+v", result)
	}
	if content, err := os.ReadFile(extra); err != nil || string(content) != "survives merge restore" {
		t.Fatalf("staging touched live media: %q, %v", content, err)
	}
	if content, err := os.ReadFile(filepath.Join(s.DataDir, filepath.FromSlash(bookRel))); err != nil || !bytes.Equal(content, book) {
		t.Fatalf("staging did not relink the snapshot book: %q, %v", content, err)
	}
	if _, err := s.Stage(ctx, bytes.NewReader(nil), testPassphrase); !errors.Is(err, ErrPending) {
		t.Fatalf("second restore = %v", err)
	}
	if err := databases.Close(); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		write(t, filepath.Join(s.DataDir, "pandalibrary.db"+suffix), "stale sidecar")
	}
	if err := s.ApplyPending(ctx); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Stat(filepath.Join(s.DataDir, "pandalibrary.db"+suffix)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("stale SQLite sidecar survived restore: %s, %v", suffix, err)
		}
	}
	if s.Pending() {
		t.Fatal("restore is still pending")
	}
	// Media is merged, not replaced: an extra blob survives the restore.
	if _, err := os.Stat(extra); err != nil {
		t.Fatalf("merge restore removed an extra blob: %v", err)
	}
	restored, err := db.Open(ctx, filepath.Join(s.DataDir, "pandalibrary.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	var username string
	if err := restored.Reader.QueryRow("SELECT username FROM users").Scan(&username); err != nil || username != "original" {
		t.Fatalf("database not restored: %s, %v", username, err)
	}
	for _, name := range []string{"keep.txt", info.Name} {
		if _, err := os.Stat(filepath.Join(s.directory(), name)); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.List()
	if err != nil || len(list) != 1 || list[0].Name != info.Name || !list[0].Encrypted || list[0].Media == nil {
		t.Fatalf("saved archive list = %+v, %v", list, err)
	}
	// Deleting the set removes only its snapshot links, never the live blob.
	if err := s.Delete(info.Name); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(filepath.Join(s.DataDir, filepath.FromSlash(bookRel))); err != nil || !bytes.Equal(content, book) {
		t.Fatalf("deleting the set damaged live media: %q, %v", content, err)
	}
}

func archiveEntries(t *testing.T, s *Service, name, passphrase string) map[string]bool {
	t.Helper()
	file, err := s.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	decrypted, _, err := decryptReader(file, passphrase)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(decrypted)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	seen := map[string]bool{}
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		seen[header.Name] = true
	}
	return seen
}

func archive(t *testing.T, headers []*tar.Header, contents [][]byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	for i, h := range headers {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if i < len(contents) && contents[i] != nil {
			if _, err := tw.Write(contents[i]); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestRejectInvalidArchivesWithoutModifyingData(t *testing.T) {
	s, _ := fixture(t)
	write(t, filepath.Join(s.Dirs["files"], "sentinel"), "unchanged")
	badDB := []byte("not SQLite")
	sum := sha256.Sum256(badDB)
	m, err := json.Marshal(manifest{Version: 1, Files: map[string]record{
		"pandalibrary.db": {int64(len(badDB)), hex.EncodeToString(sum[:])},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for name, h := range map[string]*tar.Header{
		"traversal": {Name: "../escaped", Typeflag: tar.TypeReg},
		"absolute":  {Name: "/escaped", Typeflag: tar.TypeReg},
		"windows":   {Name: `files\..\escaped`, Typeflag: tar.TypeReg},
		"drive":     {Name: "C:/escaped", Typeflag: tar.TypeReg},
		"symlink":   {Name: "files/link", Typeflag: tar.TypeSymlink, Linkname: "../outside"},
		"hardlink":  {Name: "files/link", Typeflag: tar.TypeLink, Linkname: "pandalibrary.db"},
		"device":    {Name: "files/device", Typeflag: tar.TypeChar},
		"reserved":  {Name: "files/CON.txt", Typeflag: tar.TypeReg},
		"backups":   {Name: "backups/overwrite", Typeflag: tar.TypeReg},
		"depth":     {Name: "files/" + strings.Repeat("a/", 33) + "file", Typeflag: tar.TypeReg},
	} {
		t.Run(name, func(t *testing.T) {
			data := archive(t, []*tar.Header{h}, nil)
			if _, err := s.Stage(context.Background(), bytes.NewReader(data), testPassphrase); !errors.Is(err, ErrInvalid) {
				t.Fatalf("accepted archive: %v", err)
			}
		})
	}
	headers := []*tar.Header{{Name: "pandalibrary.db", Typeflag: tar.TypeReg, Size: int64(len(badDB))}}
	contents := [][]byte{badDB}
	for _, root := range roots {
		headers = append(headers, &tar.Header{Name: root, Typeflag: tar.TypeDir})
		contents = append(contents, nil)
	}
	headers = append(headers, &tar.Header{Name: "manifest.json", Typeflag: tar.TypeReg, Size: int64(len(m))})
	contents = append(contents, m)
	cases := map[string][]byte{
		"invalid database": archive(t, headers, contents),
		"duplicate": archive(t, []*tar.Header{
			{Name: "files/a", Typeflag: tar.TypeReg}, {Name: "files/a", Typeflag: tar.TypeReg},
		}, nil),
		"case duplicate": archive(t, []*tar.Header{
			{Name: "files/A", Typeflag: tar.TypeReg}, {Name: "files/a", Typeflag: tar.TypeReg},
		}, nil),
		"missing manifest": archive(t, []*tar.Header{{Name: "files", Typeflag: tar.TypeDir}}, nil),
	}
	info, err := s.Create(context.Background(), testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	valid, err := os.ReadFile(filepath.Join(s.directory(), info.Name))
	if err != nil {
		t.Fatal(err)
	}
	cases["truncated gzip"] = valid[:len(valid)-6]
	cases["trailing junk"] = append(append([]byte{}, valid...), []byte("junk")...)
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := s.Stage(context.Background(), bytes.NewReader(data), testPassphrase); !errors.Is(err, ErrInvalid) {
				t.Fatalf("accepted archive: %v", err)
			}
		})
	}
	if s.Pending() {
		t.Fatal("invalid restore was staged")
	}
	content, err := os.ReadFile(filepath.Join(s.Dirs["files"], "sentinel"))
	if err != nil || string(content) != "unchanged" {
		t.Fatalf("live data changed: %q, %v", content, err)
	}
}

func TestInterruptedRestoreRollsBackBeforeOpeningData(t *testing.T) {
	s, databases := fixture(t)
	if err := databases.Close(); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(s.Dirs["files"], "example")
	write(t, target, "new")
	old := target + ".old"
	write(t, old, "original")
	if err := s.prepare(); err != nil {
		t.Fatal(err)
	}
	j := journal{Entries: []replacement{{Target: target, New: target + ".new", Old: old, HadOld: true}}}
	if err := s.saveJournal(j); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(target)
	if err != nil || string(content) != "original" {
		t.Fatalf("rollback = %q, %v", content, err)
	}
}

func TestPlainTarCaseAliasesAreRejectedBeforeDatabaseValidation(t *testing.T) {
	s, _ := fixture(t)
	data := archive(t, []*tar.Header{
		{Name: "files/Sub/a", Typeflag: tar.TypeReg},
		{Name: "files/sub/b", Typeflag: tar.TypeReg},
	}, nil)
	_, err := s.Stage(context.Background(), bytes.NewReader(data), "")
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "case-colliding paths") {
		t.Fatalf("case alias was not rejected by path validation: %v", err)
	}
}

func TestInterruptedRestoreRecoversDatabaseAndSidecarsTogether(t *testing.T) {
	s, databases := fixture(t)
	if err := databases.Close(); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(s.DataDir, "pandalibrary.db")
	original, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	walPath := dbPath + "-wal"
	shmPath := dbPath + "-shm"
	write(t, walPath, "original WAL")
	write(t, shmPath, "new SHM without original")
	write(t, filepath.Join(s.Dirs["files"], "original"), "original media")
	j := journal{Entries: []replacement{
		{Target: dbPath, New: dbPath + ".new", Old: dbPath + ".old", HadOld: true},
		{Target: walPath, New: walPath + ".new", Old: walPath + ".old", HadOld: true},
		{Target: shmPath, New: shmPath + ".new", Old: shmPath + ".old", HadOld: false},
		{Target: s.Dirs["files"], New: s.Dirs["files"] + ".new", Old: s.Dirs["files"] + ".old", HadOld: true},
	}}
	for _, entry := range j.Entries {
		if entry.HadOld {
			if err := os.Rename(entry.Target, entry.Old); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(t, dbPath, "partially installed database")
	write(t, filepath.Join(s.Dirs["files"], "new"), "partially installed media")
	if err := s.prepare(); err != nil {
		t.Fatal(err)
	}
	if err := s.saveJournal(j); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(dbPath)
	if err != nil || !bytes.Equal(content, original) {
		t.Fatalf("original database not recovered: %v", err)
	}
	content, err = os.ReadFile(walPath)
	if err != nil || string(content) != "original WAL" {
		t.Fatalf("original WAL not recovered: %q, %v", content, err)
	}
	if _, err := os.Stat(shmPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("new SHM survived rollback: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.Dirs["files"], "original")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.Dirs["files"], "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("new media survived rollback: %v", err)
	}
	if err := s.ApplyPending(context.Background()); err != nil {
		t.Fatalf("recovery was not restart-safe: %v", err)
	}
}

func TestCommittedRestoreRecoveryKeepsNewDataAndFinishesCleanup(t *testing.T) {
	s, databases := fixture(t)
	if err := databases.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.prepare(); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(s.Dirs["files"], "example")
	write(t, target, "restored")
	write(t, target+".old", "original")
	write(t, filepath.Join(s.directory(), pendingArchiveName), "already applied archive")
	write(t, filepath.Join(s.directory(), "keep.txt"), "preserve")
	j := journal{Committed: true, Entries: []replacement{
		{Target: target, New: target + ".new", Old: target + ".old", HadOld: true},
	}}
	if err := s.saveJournal(j); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(target)
	if err != nil || string(content) != "restored" {
		t.Fatalf("committed data rolled back: %q, %v", content, err)
	}
	for _, name := range []string{target + ".old", filepath.Join(s.directory(), pendingArchiveName), filepath.Join(s.directory(), journalName)} {
		if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("committed cleanup incomplete: %s, %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(s.directory(), "keep.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestProcessLockAndUnsafeStorage(t *testing.T) {
	dir := testDirectory(t)
	lock, err := Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := Acquire(dir); err == nil {
		second.Close()
		t.Fatal("second process lock succeeded")
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	lock, err = Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	lock.Close()
	if _, err := New(config.Config{DataDir: dir, DropDir: filepath.Join(dir, "files")}, nil, nil); err == nil {
		t.Fatal("overlapping storage accepted")
	}
}

func TestDeleteBackupArchive(t *testing.T) {
	service, err := New(config.Config{DataDir: filepath.Join(testDirectory(t), "data")}, nil, &sync.RWMutex{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.prepare(); err != nil {
		t.Fatal(err)
	}
	name := "full-test.tar.gz"
	archive := filepath.Join(service.directory(), name)
	if err := os.WriteFile(archive, []byte("archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(name); err != nil {
		t.Fatalf("delete = %v", err)
	}
	if _, err := os.Stat(archive); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("archive still exists: %v", err)
	}
	if err := service.Delete(name); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete = %v", err)
	}
	for _, invalid := range []string{"../escape", pendingArchiveName, "full-test.tar.gz/../x", ""} {
		if err := service.Delete(invalid); !errors.Is(err, ErrInvalid) {
			t.Fatalf("delete %q = %v", invalid, err)
		}
	}
}
