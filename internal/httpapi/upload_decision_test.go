package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// decisionFB2 builds the smallest FB2 the importer accepts with the given
// metadata. Distinct titles or authors produce distinct content hashes.
func decisionFB2(title, firstName, lastName string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><FictionBook><description><title-info>` +
		`<book-title>` + title + `</book-title>` +
		`<author><first-name>` + firstName + `</first-name><last-name>` + lastName + `</last-name></author>` +
		`</title-info></description></FictionBook>`
}

type uploadDecisionItem struct {
	ID      int64  `json:"id"`
	RelPath string `json:"rel_path"`
	Status  string `json:"status"`
}

type uploadContentNotice struct {
	Kind        string `json:"kind"`
	BookID      int64  `json:"book_id"`
	BookTitle   string `json:"book_title"`
	LibraryName string `json:"library_name"`
}

type uploadDecision struct {
	Kind        string  `json:"kind"`
	ItemID      int64   `json:"item_id"`
	BookID      *int64  `json:"book_id"`
	BookTitle   *string `json:"book_title"`
	LibraryName *string `json:"library_name"`
	CanAttach   *bool   `json:"can_attach"`
	Candidates  []struct {
		BookID int64 `json:"book_id"`
		Score  int64 `json:"score"`
	} `json:"candidates"`
}

type uploadDecisionResponse struct {
	Item        uploadDecisionItem   `json:"item"`
	Decision    uploadDecision       `json:"decision"`
	ImportJobID *int64               `json:"import_job_id"`
	Notice      *uploadContentNotice `json:"notice"`
}

func submitDecisionUpload(t *testing.T, f catalogHTTPFixture, cookie *http.Cookie, libraryID int64,
	name, title, firstName, lastName string) *httptest.ResponseRecorder {
	t.Helper()
	body, contentType := multipartBody(t,
		uploadPart{name: "library_id", data: fmt.Sprintf("%d", libraryID)},
		uploadPart{name: "file", filename: name, data: decisionFB2(title, firstName, lastName)})
	return f.request(http.MethodPost, "/api/v1/uploads", bytes.NewReader(body), cookie,
		map[string]string{"Content-Type": contentType})
}

func decodeUploadDecision(t *testing.T, response *httptest.ResponseRecorder) uploadDecisionResponse {
	t.Helper()
	var decoded uploadDecisionResponse
	if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode %s: %v", response.Body.String(), err)
	}
	return decoded
}

func waitForUploadState(t *testing.T, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// waitForImportedBook waits until the catalog owns the uploaded title and no
// heap item is left behind.
func waitForImportedBook(t *testing.T, f catalogHTTPFixture, title string) int64 {
	t.Helper()
	var bookID int64
	waitForUploadState(t, "the uploaded book to be imported", func() bool {
		var heap int
		if err := f.db.Reader.QueryRow(`SELECT count(*) FROM bookheap_items`).Scan(&heap); err != nil || heap != 0 {
			return false
		}
		return f.db.Reader.QueryRow(`SELECT id FROM books WHERE title = ? AND library_id = 10`, title).Scan(&bookID) == nil
	})
	return bookID
}

func TestUploadDuplicateLibraryBookHTTP(t *testing.T) {
	f, service, _ := importFixture(t, 1<<20)
	if err := service.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := submitDecisionUpload(t, f, f.admin, 10, "duplicate.fb2", "Duplicate Title", "Dup", "Author")
	if first.Code != http.StatusAccepted {
		t.Fatalf("first upload = %d %s", first.Code, first.Body.String())
	}
	bookID := waitForImportedBook(t, f, "Duplicate Title")

	second := submitDecisionUpload(t, f, f.admin, 10, "duplicate-again.fb2", "Duplicate Title", "Dup", "Author")
	if second.Code != http.StatusConflict {
		t.Fatalf("duplicate upload = %d %s", second.Code, second.Body.String())
	}
	var problem map[string]any
	if err := json.Unmarshal(second.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if problem["detail"] != "A file with the same content already exists." {
		t.Fatalf("problem = %v", problem)
	}
	if problem["duplicate_of_book_id"] != float64(bookID) {
		t.Fatalf("duplicate book = %v, want %d", problem["duplicate_of_book_id"], bookID)
	}
	if problem["duplicate_of_book_title"] != "Duplicate Title" || problem["duplicate_of_library_name"] != "Main" {
		t.Fatalf("duplicate hints = %v", problem)
	}
}

func TestUploadRestoreSoftDeletedBookHTTP(t *testing.T) {
	f, service, _ := importFixture(t, 1<<20)
	if err := service.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := submitDecisionUpload(t, f, f.admin, 10, "restore.fb2", "Restore Title", "Rest", "Author")
	if first.Code != http.StatusAccepted {
		t.Fatalf("first upload = %d %s", first.Code, first.Body.String())
	}
	bookID := waitForImportedBook(t, f, "Restore Title")
	var fileID int64
	if err := f.db.Reader.QueryRow(`SELECT id FROM book_files WHERE book_id = ? ORDER BY id LIMIT 1`, bookID).Scan(&fileID); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{`UPDATE books SET deleted_at = 1000, archived_at = 1000, purged_at = 1000 WHERE id = ?`, []any{bookID}},
		{`UPDATE book_files SET deleted_at = 1000, blob_purged_at = 1000 WHERE id = ?`, []any{fileID}},
	} {
		if _, err := f.db.Writer.Exec(statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}

	second := submitDecisionUpload(t, f, f.admin, 10, "restore-again.fb2", "Restore Title", "Rest", "Author")
	if second.Code != http.StatusAccepted {
		t.Fatalf("restore upload = %d %s", second.Code, second.Body.String())
	}
	decoded := decodeUploadDecision(t, second)
	if decoded.Decision.Kind != "restore" || decoded.Decision.BookID == nil || *decoded.Decision.BookID != bookID ||
		decoded.Decision.BookTitle == nil || *decoded.Decision.BookTitle != "Restore Title" ||
		decoded.Decision.LibraryName == nil || *decoded.Decision.LibraryName != "Main" {
		t.Fatalf("restore decision = %+v", decoded.Decision)
	}
	var state string
	if err := f.db.Reader.QueryRow(`SELECT decision_state FROM bookheap_items WHERE id = ?`, decoded.Item.ID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "pending" {
		t.Fatalf("decision state = %q, want pending", state)
	}

	restored := f.request(http.MethodPost, fmt.Sprintf("/api/v1/uploads/%d/restore", decoded.Item.ID), nil, f.admin, nil)
	if restored.Code != http.StatusOK {
		t.Fatalf("restore = %d %s", restored.Code, restored.Body.String())
	}
	var result struct {
		BookID     int64 `json:"book_id"`
		BookFileID int64 `json:"book_file_id"`
	}
	if err := json.Unmarshal(restored.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.BookID != bookID || result.BookFileID != fileID {
		t.Fatalf("restored %+v, want book %d file %d", result, bookID, fileID)
	}

	var booksCleared, filesCleared bool
	if err := f.db.Reader.QueryRow(`SELECT deleted_at IS NULL AND archived_at IS NULL AND purged_at IS NULL FROM books WHERE id = ?`, bookID).Scan(&booksCleared); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Reader.QueryRow(`SELECT deleted_at IS NULL AND blob_purged_at IS NULL FROM book_files WHERE id = ?`, fileID).Scan(&filesCleared); err != nil {
		t.Fatal(err)
	}
	if !booksCleared || !filesCleared {
		t.Fatalf("tombstones remain: book=%t file=%t", booksCleared, filesCleared)
	}
	var items int
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM bookheap_items WHERE id = ?`, decoded.Item.ID).Scan(&items); err != nil || items != 0 {
		t.Fatalf("restored heap item remains: %d %v", items, err)
	}
}

func TestUploadCrossLibraryImportsWithNotice(t *testing.T) {
	f, service, _ := importFixture(t, 1<<20)
	if err := service.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := submitDecisionUpload(t, f, f.admin, 10, "cross-origin.fb2", "Cross Library", "Cross", "Author")
	if first.Code != http.StatusAccepted {
		t.Fatalf("first upload = %d %s", first.Code, first.Body.String())
	}
	bookID := waitForImportedBook(t, f, "Cross Library")

	second := submitDecisionUpload(t, f, f.admin, 20, "cross-target.fb2", "Cross Library", "Cross", "Author")
	if second.Code != http.StatusAccepted {
		t.Fatalf("cross-library upload = %d %s", second.Code, second.Body.String())
	}
	decoded := decodeUploadDecision(t, second)
	if decoded.Decision.Kind != "" {
		t.Fatalf("cross-library upload paused with decision = %+v", decoded.Decision)
	}
	if decoded.ImportJobID == nil {
		t.Fatalf("cross-library upload was not queued: %s", second.Body.String())
	}
	if decoded.Notice == nil || decoded.Notice.Kind != "cross_library" ||
		decoded.Notice.BookID != bookID || decoded.Notice.BookTitle != "Cross Library" ||
		decoded.Notice.LibraryName != "Main" {
		t.Fatalf("cross-library notice = %+v", decoded.Notice)
	}
	waitForUploadState(t, "the cross-library copy to import", func() bool {
		var heap, books int
		if err := f.db.Reader.QueryRow(`SELECT count(*) FROM bookheap_items`).Scan(&heap); err != nil || heap != 0 {
			return false
		}
		return f.db.Reader.QueryRow(`SELECT count(*) FROM books WHERE title = ?`, "Cross Library").Scan(&books) == nil && books == 2
	})
	var sha string
	if err := f.db.Reader.QueryRow(`SELECT sha256 FROM book_files WHERE book_id = ?`, bookID).Scan(&sha); err != nil {
		t.Fatal(err)
	}
	var files, hashes int
	if err := f.db.Reader.QueryRow(`SELECT count(*), count(DISTINCT sha256) FROM book_files WHERE sha256 = ?`, sha).Scan(&files, &hashes); err != nil {
		t.Fatal(err)
	}
	if files != 2 || hashes != 1 {
		t.Fatalf("shared content rows = %d, distinct hashes = %d", files, hashes)
	}
}

func TestUploadDecisionDiscardHTTP(t *testing.T) {
	f, _, root := importFixture(t, 1<<20)
	upload := submitDecisionUpload(t, f, f.admin, 10, "discard.fb2", "Visible", "Shared", "Author")
	if upload.Code != http.StatusAccepted {
		t.Fatalf("upload = %d %s", upload.Code, upload.Body.String())
	}
	decoded := decodeUploadDecision(t, upload)
	if decoded.Decision.Kind != "candidates" || len(decoded.Decision.Candidates) == 0 || decoded.Item.RelPath == "" {
		t.Fatalf("candidates decision = %+v", decoded)
	}
	discard := f.request(http.MethodPost, fmt.Sprintf("/api/v1/uploads/%d/decision", decoded.Item.ID),
		strings.NewReader(`{"action":"discard"}`), f.admin, map[string]string{"Content-Type": "application/json"})
	if discard.Code != http.StatusNoContent {
		t.Fatalf("discard = %d %s", discard.Code, discard.Body.String())
	}
	var items int
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM bookheap_items WHERE id = ?`, decoded.Item.ID).Scan(&items); err != nil || items != 0 {
		t.Fatalf("discarded heap item remains: %d %v", items, err)
	}
	if _, err := os.Stat(filepath.Join(root, "bookheap", filepath.FromSlash(decoded.Item.RelPath))); !os.IsNotExist(err) {
		t.Fatalf("discarded heap file remains: %v", err)
	}
}

func TestUploadDecisionAttachHTTP(t *testing.T) {
	f, service, _ := importFixture(t, 1<<20)
	if err := service.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	upload := submitDecisionUpload(t, f, f.admin, 10, "attach.fb2", "Visible", "Shared", "Author")
	if upload.Code != http.StatusAccepted {
		t.Fatalf("upload = %d %s", upload.Code, upload.Body.String())
	}
	decoded := decodeUploadDecision(t, upload)
	if decoded.Decision.Kind != "candidates" {
		t.Fatalf("attach candidates = %+v", decoded.Decision)
	}
	attach := f.request(http.MethodPost, fmt.Sprintf("/api/v1/uploads/%d/decision", decoded.Item.ID),
		strings.NewReader(`{"action":"attach","attach_book_id":101}`), f.admin, map[string]string{"Content-Type": "application/json"})
	if attach.Code != http.StatusAccepted {
		t.Fatalf("attach = %d %s", attach.Code, attach.Body.String())
	}
	var accepted uploadDecisionResponse
	if err := json.Unmarshal(attach.Body.Bytes(), &accepted); err != nil || accepted.ImportJobID == nil {
		t.Fatalf("attach body = %s (%v)", attach.Body.String(), err)
	}
	waitForUploadState(t, "the attachment to import", func() bool {
		var files int
		return f.db.Reader.QueryRow(`SELECT count(*) FROM book_files WHERE book_id = 101`).Scan(&files) == nil && files == 2
	})
}

func TestSubmissionFilePreviewHeaders(t *testing.T) {
	f, _, root := importFixture(t, 1<<20)
	heap := filepath.Join(root, "bookheap")
	if err := os.MkdirAll(heap, 0o750); err != nil {
		t.Fatal(err)
	}
	content := []byte(`{"preview":"pdf"}`)
	if err := os.WriteFile(filepath.Join(heap, "preview.pdf"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(context.Background(), `
INSERT INTO bookheap_items (id, rel_path, file_name, size_bytes, mtime_ns, sha256, format, title,
    authors, source, status, visibility, approval_state, added_by, created_at, updated_at)
VALUES (900, 'preview.pdf', 'preview.pdf', ?, 1, NULL, 'pdf', 'Preview Only', '[]', 'upload', 'ready',
    'library', 'pending_review', 2, 1, 1)`, len(content)); err != nil {
		t.Fatal(err)
	}

	response := f.request(http.MethodGet, "/api/v1/admin/uploads/submissions/900/file", nil, f.admin, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", response.Code, response.Body.String())
	}
	header := response.Header()
	if got := header.Get("Content-Type"); got != "application/pdf" {
		t.Fatalf("preview content type = %q, want application/pdf", got)
	}
	if got := header.Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Fatalf("preview X-Frame-Options = %q, want SAMEORIGIN", got)
	}
	if got := header.Get("Content-Security-Policy"); !strings.Contains(got, "frame-ancestors 'self'") {
		t.Fatalf("preview Content-Security-Policy = %q, want frame-ancestors 'self'", got)
	}
	if got := strings.ToLower(header.Get("Content-Disposition")); !strings.Contains(got, "inline") {
		t.Fatalf("preview Content-Disposition = %q, want inline", got)
	}
	if got := header.Get("Content-Security-Policy"); !strings.Contains(got, "default-src") {
		t.Fatalf("preview Content-Security-Policy = %q, want the global directives", got)
	}

	head := f.request(http.MethodHead, "/api/v1/admin/uploads/submissions/900/file", nil, f.admin, nil)
	if head.Code != http.StatusOK {
		t.Fatalf("HEAD preview = %d %s", head.Code, head.Body.String())
	}
	if head.Body.Len() != 0 {
		t.Fatalf("HEAD preview body = %q, want empty", head.Body.String())
	}
	headHeader := head.Header()
	if got := headHeader.Get("Content-Type"); got != "application/pdf" {
		t.Fatalf("HEAD preview content type = %q, want application/pdf", got)
	}
	if got := headHeader.Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Fatalf("HEAD preview X-Frame-Options = %q, want SAMEORIGIN", got)
	}
	if got := headHeader.Get("Content-Security-Policy"); !strings.Contains(got, "frame-ancestors 'self'") ||
		!strings.Contains(got, "default-src") {
		t.Fatalf("HEAD preview Content-Security-Policy = %q, want frame-ancestors 'self' and default-src", got)
	}
	if got := strings.ToLower(headHeader.Get("Content-Disposition")); !strings.Contains(got, "inline") {
		t.Fatalf("HEAD preview Content-Disposition = %q, want inline", got)
	}
}

func TestSubmissionContentType(t *testing.T) {
	for _, test := range []struct {
		name string
		want string
	}{
		{"preview.PDF", "application/pdf"},
		{"book.epub", "application/epub+zip"},
		{"book.unknown", "application/octet-stream"},
	} {
		if got := submissionContentType(test.name); got != test.want {
			t.Errorf("submissionContentType(%q) = %q, want %q", test.name, got, test.want)
		}
	}
}
