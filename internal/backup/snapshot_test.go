package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMediaDownloadStreamsTheSnapshotAndSupportsRanges(t *testing.T) {
	s, _ := fixture(t)
	body := []byte("book body for the media tar")
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	rel := "files/" + hash[:2] + "/" + hash + ".epub"
	write(t, filepath.Join(s.DataDir, filepath.FromSlash(rel)), string(body))

	info, err := s.Create(context.Background(), testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	if info.Media == nil || info.Media.Parts != 1 {
		t.Fatalf("media info = %+v", info.Media)
	}

	download, err := s.OpenMedia(info.Set, 0)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(download)
	if err != nil {
		t.Fatal(err)
	}
	if err := download.Close(); err != nil {
		t.Fatal(err)
	}
	if int64(len(data)) != download.Size() {
		t.Fatalf("stream size %d does not match the reported size %d", len(data), download.Size())
	}

	tr := tar.NewReader(bytes.NewReader(data))
	found := false
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == rel {
			content, err := io.ReadAll(tr)
			if err != nil || !bytes.Equal(content, body) {
				t.Fatalf("tar content = %q, %v", content, err)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("media tar does not contain %s", rel)
	}

	// Byte ranges must line up with the same deterministic layout.
	second, err := s.OpenMedia(info.Set, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if _, err := second.Seek(700, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	window := make([]byte, 900)
	if _, err := io.ReadFull(second, window); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(window, data[700:1600]) {
		t.Fatal("byte range does not match the full stream")
	}
}

func TestMediaPartsSplitAtEntryBoundaries(t *testing.T) {
	members := []mediaMember{
		{path: "files/aa/first", size: 300 << 20},
		{path: "files/bb/second", size: 300 << 20},
		{path: "files/cc/third", size: 10},
	}
	index, err := newMediaIndex(t.TempDir(), "0123456789abcdef0123456789abcdef", time.Unix(1700000000, 0).UTC(), members, defaultPartSize)
	if err != nil {
		t.Fatal(err)
	}
	if index.PartCount() != 2 {
		t.Fatalf("parts = %d, want 2", index.PartCount())
	}
	for part := 1; part <= index.PartCount(); part++ {
		begin, end, ok := index.PartBounds(part)
		if !ok || begin >= end {
			t.Fatalf("part %d bounds = %d..%d, %v", part, begin, end, ok)
		}
	}
	if _, _, ok := index.PartBounds(3); ok {
		t.Fatal("out-of-range part accepted")
	}
	if mediaDownloadName("full-20260101-000000-"+index.Set(), 2, 3) !=
		"full-20260101-000000-"+index.Set()+"-media-part002-of003.tar" {
		t.Fatalf("part name = %q", mediaDownloadName("full-x", 2, 3))
	}
}

func TestStageMediaMergesAndIsIdempotent(t *testing.T) {
	s, _ := fixture(t)
	body := []byte("book body staged from a media volume")
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	rel := "files/" + hash[:2] + "/" + hash + ".epub"
	live := filepath.Join(s.DataDir, filepath.FromSlash(rel))
	write(t, live, string(body))

	info, err := s.Create(context.Background(), testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	download, err := s.OpenMedia(info.Set, 0)
	if err != nil {
		t.Fatal(err)
	}
	volume, err := io.ReadAll(download)
	if err != nil {
		t.Fatal(err)
	}
	if err := download.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(live); err != nil {
		t.Fatal(err)
	}
	result, err := s.StageMedia(context.Background(), bytes.NewReader(volume))
	if err != nil {
		t.Fatal(err)
	}
	if result.Added == 0 {
		t.Fatalf("media volume was not merged: %+v", result)
	}
	if content, err := os.ReadFile(live); err != nil || !bytes.Equal(content, body) {
		t.Fatalf("merged media = %q, %v", content, err)
	}
	again, err := s.StageMedia(context.Background(), bytes.NewReader(volume))
	if err != nil {
		t.Fatal(err)
	}
	if again.Added != 0 || again.Skipped == 0 {
		t.Fatalf("re-uploading a volume was not a no-op: %+v", again)
	}
}

func TestProgressReportsCompletion(t *testing.T) {
	s, _ := fixture(t)
	write(t, filepath.Join(s.Dirs["files"], "nested", "content"), "media")
	info, err := s.Create(context.Background(), testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	progress := s.Progress()
	if progress.State != StateCompleted || progress.Percent != 100 || progress.Error != "" {
		t.Fatalf("progress = %+v", progress)
	}
	if progress.Backup == nil || progress.Backup.Name != info.Name {
		t.Fatalf("progress backup = %+v", progress.Backup)
	}
	if progress.EntriesTotal == 0 || progress.BytesTotal == 0 {
		t.Fatalf("progress counters = %d/%d", progress.EntriesDone, progress.EntriesTotal)
	}
}

func TestBusyCreateIsRefused(t *testing.T) {
	s, _ := fixture(t)
	if err := s.begin("create"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(context.Background(), testPassphrase); !errors.Is(err, ErrBusy) {
		t.Fatalf("second create = %v, want ErrBusy", err)
	}
	if !s.Creating() {
		t.Fatal("creating flag was cleared by a refused create")
	}
	s.finish(Info{}, nil)
	if s.Busy() || s.Creating() {
		t.Fatal("finished operation still reports busy")
	}
}

func TestVersionOneArchiveStillReplacesEverything(t *testing.T) {
	s, databases := fixture(t)
	ctx := context.Background()
	write(t, filepath.Join(s.Dirs["files"], "nested", "content"), "original files")
	snapshot := filepath.Join(t.TempDir(), "pandalibrary.db")
	if _, err := databases.Writer.ExecContext(ctx, "VACUUM INTO ?", snapshot); err != nil {
		t.Fatal(err)
	}
	dbBytes, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]record{}
	sum := sha256.Sum256([]byte("original files"))
	files["files/nested/content"] = record{int64(len("original files")), hex.EncodeToString(sum[:])}
	dbSum := sha256.Sum256(dbBytes)
	files["pandalibrary.db"] = record{int64(len(dbBytes)), hex.EncodeToString(dbSum[:])}
	manifestBytes, err := json.Marshal(manifest{Version: 1, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	headers := []*tar.Header{
		{Name: "pandalibrary.db", Typeflag: tar.TypeReg, Size: int64(len(dbBytes))},
		{Name: "files", Typeflag: tar.TypeDir},
		{Name: "files/nested", Typeflag: tar.TypeDir},
		{Name: "files/nested/content", Typeflag: tar.TypeReg, Size: int64(len("original files"))},
	}
	contents := [][]byte{dbBytes, nil, nil, []byte("original files")}
	for _, root := range roots {
		if root == "files" {
			continue
		}
		headers = append(headers, &tar.Header{Name: root, Typeflag: tar.TypeDir})
		contents = append(contents, nil)
	}
	headers = append(headers, &tar.Header{Name: "manifest.json", Typeflag: tar.TypeReg, Size: int64(len(manifestBytes))})
	contents = append(contents, manifestBytes)
	legacy := archive(t, headers, contents)

	if err := os.Remove(filepath.Join(s.Dirs["files"], "nested", "content")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(s.Dirs["files"], "extra"), "must disappear")
	if err := databases.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Stage(ctx, bytes.NewReader(legacy), ""); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyPending(ctx); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(filepath.Join(s.Dirs["files"], "nested", "content")); err != nil || string(content) != "original files" {
		t.Fatalf("legacy media restore = %q, %v", content, err)
	}
	if _, err := os.Stat(filepath.Join(s.Dirs["files"], "extra")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy restore kept an extra file: %v", err)
	}
}
