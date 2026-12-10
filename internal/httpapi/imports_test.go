package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/bookheap"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/importer"
	"pandalibrary/internal/messages"
	"pandalibrary/internal/uploads"
)

func importFixture(t *testing.T, limit int64) (catalogHTTPFixture, *importer.Service, string) {
	t.Helper()
	f := newCatalogHTTPFixture(t)
	root := t.TempDir()
	blobs, err := blobstore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	catalogService, err := catalog.NewService(f.db.Writer, f.db.Reader, blobs)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service, err := importer.New(importer.Options{Writer: f.db.Writer, Reader: f.db.Reader, Blobs: blobs, Catalog: catalogService,
		DataDir: root, DropDir: filepath.Join(root, "drop"), MaxBytes: limit, Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := service.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	authentication, err := auth.NewService(context.Background(), f.db.Writer, f.db.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	messagesService, err := messages.New(f.db.Writer, f.db.Reader)
	if err != nil {
		t.Fatal(err)
	}
	uploadsService, err := uploads.New(f.db.Writer, f.db.Reader, messagesService)
	if err != nil {
		t.Fatal(err)
	}
	heapService, err := bookheap.New(bookheap.Options{Writer: f.db.Writer, Reader: f.db.Reader, Blobs: blobs,
		Dir: filepath.Join(root, "bookheap"), MaxBytes: limit, Logger: logger, Importer: service, Catalog: catalogService,
		Policy: uploadsService, Notifier: uploadsService, Quota: allowQuota{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := heapService.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	f.router, err = NewRouter(RouterOptions{Database: f.db.Reader, Ready: func() bool { return true }, Logger: logger, MaxBodyBytes: limit,
		Assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}}, Mounts: []Mount{
			ImportMount(service, catalogService, authentication, logger),
			UploadsMount(heapService, uploadsService, catalogService, authentication, logger),
		}})
	if err != nil {
		t.Fatal(err)
	}
	return f, service, root
}

type uploadPart struct{ name, filename, data string }

func multipartBody(t *testing.T, parts ...uploadPart) ([]byte, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, part := range parts {
		params := map[string]string{"name": part.name}
		if part.filename != "" {
			params["filename"] = part.filename
		}
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", mime.FormatMediaType("form-data", params))
		field, err := writer.CreatePart(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(field, part.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes(), writer.FormDataContentType()
}

func TestImportHTTPAuthorizationAndMultipartValidation(t *testing.T) {
	f, _, root := importFixture(t, 1<<20)
	valid := []uploadPart{{name: "library_id", data: "10"}, {name: "file", filename: "The Book.fb2", data: `<FictionBook><description><title-info/></description></FictionBook>`}}
	for _, test := range []struct {
		name    string
		parts   []uploadPart
		cookie  *http.Cookie
		target  string
		want    int
		headers map[string]string
	}{
		{"unauthenticated", valid, nil, "/api/v1/uploads", 401, nil},
		{"cross-origin", valid, f.admin, "/api/v1/uploads", 403, map[string]string{"Sec-Fetch-Site": "cross-site"}},
		{"missing-file", valid[:1], f.admin, "/api/v1/uploads", 400, nil},
		{"missing-library", valid[1:], f.admin, "/api/v1/uploads", 400, nil},
		{"bad-library", []uploadPart{{name: "library_id", data: "-1"}, valid[1]}, f.admin, "/api/v1/uploads", 400, nil},
		{"missing-library-row", []uploadPart{{name: "library_id", data: "9999"}, valid[1]}, f.admin, "/api/v1/uploads", 404, nil},
		{"extra-part", append(append([]uploadPart{}, valid...), uploadPart{name: "unexpected", data: "x"}), f.admin, "/api/v1/uploads", 400, nil},
		{"two-files", append(append([]uploadPart{}, valid...), valid[1]), f.admin, "/api/v1/uploads", 400, nil},
		{"path-filename", []uploadPart{valid[0], {name: "file", filename: "../book.fb2", data: "x"}}, f.admin, "/api/v1/uploads", 415, nil},
		{"empty-file", []uploadPart{valid[0], {name: "file", filename: "empty.epub"}}, f.admin, "/api/v1/uploads", 400, nil},
		{"hidden-book", valid[1:], f.admin, "/api/v1/books/103/files", 404, nil},
		{"invalid-book-id", valid[1:], f.admin, "/api/v1/books/no/files", 400, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			body, contentType := multipartBody(t, test.parts...)
			headers := map[string]string{"Content-Type": contentType}
			for key, value := range test.headers {
				headers[key] = value
			}
			response := f.request(http.MethodPost, test.target, bytes.NewReader(body), test.cookie, headers)
			if response.Code != test.want || !strings.Contains(response.Header().Get("Content-Type"), "application/problem+json") {
				t.Fatalf("response %d %s", response.Code, response.Body.String())
			}
		})
	}
	entries, err := os.ReadDir(filepath.Join(root, "tmp"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			t.Errorf("leaked upload: %s", entry.Name())
		}
	}
	var count int
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM import_jobs`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("invalid jobs persisted %d %v", count, err)
	}

	// A reader may submit: the upload is accepted into the review sandbox.
	body, contentType := multipartBody(t, valid...)
	response := f.request(http.MethodPost, "/api/v1/uploads", bytes.NewReader(body), f.reader, map[string]string{"Content-Type": contentType})
	if response.Code != http.StatusAccepted {
		t.Fatalf("reader upload = %d %s", response.Code, response.Body.String())
	}
}

func TestImportHTTPAcceptedHistoryAndAttachment(t *testing.T) {
	f, service, _ := importFixture(t, 1<<20)
	data := `<FictionBook><description><title-info><book-title>Imported Fixture</book-title></title-info></description></FictionBook>`
	body, contentType := multipartBody(t, uploadPart{name: "file", filename: "Book.fb2", data: data}, uploadPart{name: "library_id", data: "10"})
	response := f.request(http.MethodPost, "/api/v1/uploads", bytes.NewReader(body), f.admin, map[string]string{"Content-Type": contentType})
	if response.Code != 202 {
		t.Fatalf("upload %d %s", response.Code, response.Body.String())
	}
	var accepted struct {
		ImportJobID *int64 `json:"import_job_id"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &accepted); err != nil || accepted.ImportJobID == nil || *accepted.ImportJobID < 1 {
		t.Fatalf("accepted %+v %v", accepted, err)
	}
	body, contentType = multipartBody(t, uploadPart{name: "file", filename: "Another.fb2", data: strings.ReplaceAll(data, "Imported Fixture", "Attachment Fixture")})
	attachment := f.request(http.MethodPost, "/api/v1/books/101/files", bytes.NewReader(body), f.admin, map[string]string{"Content-Type": contentType})
	if attachment.Code != 202 {
		t.Fatalf("attachment %d %s", attachment.Code, attachment.Body.String())
	}
	if err := service.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var count int
		if err := f.db.Reader.QueryRow(`SELECT count(*) FROM import_jobs WHERE status='imported'`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count == 2 {
			break
		}
		select {
		case <-deadline.C:
			t.Fatal("imports did not finish")
		case <-ticker.C:
		}
	}
	var count int
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM book_files WHERE book_id=101`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("attachment file count %d %v", count, err)
	}
	history := f.request(http.MethodGet, "/api/v1/imports?limit=1", nil, f.admin, nil)
	if history.Code != 200 || !strings.Contains(history.Body.String(), `"next_cursor":"`) {
		t.Fatalf("history %d %s", history.Code, history.Body.String())
	}
	for _, target := range []string{"/api/v1/imports?limit=101", "/api/v1/imports?cursor=-1", "/api/v1/imports?limit=1&limit=2", "/api/v1/imports?unknown=1", "/api/v1/imports?q=", "/api/v1/imports?q=one&q=two"} {
		if response := f.request(http.MethodGet, target, nil, f.admin, nil); response.Code != 400 {
			t.Errorf("%s: %d", target, response.Code)
		}
	}
	if response := f.request(http.MethodGet, "/api/v1/imports", nil, f.reader, nil); response.Code != http.StatusOK {
		t.Fatal(response.Code)
	}
}

func TestPrivateShelfUploadRouteRemoved(t *testing.T) {
	f, _, _ := importFixture(t, 1<<20)
	response := f.request(http.MethodPost, "/api/v1/me/private-shelf/uploads", nil, f.reader, nil)
	if response.Code != http.StatusNotFound && response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("private-shelf upload route still mounted: %d %s", response.Code, response.Body.String())
	}
}

func TestImportHistoryPrivacyScoping(t *testing.T) {
	f, _, _ := importFixture(t, 1<<20)
	ctx := context.Background()
	personalTwo, err := f.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	personalThree, err := f.service.EnsurePersonalLibrary(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO import_jobs (id, source, library_id, user_id, original_name, status, created_at) VALUES
		(1, 'upload', 10, 1, 'public.epub', 'failed', 1000),
		(2, 'upload', ?, 2, 'mine.epub', 'failed', 2000),
		(3, 'upload', ?, 3, 'theirs.epub', 'failed', 3000)`, personalTwo, personalThree); err != nil {
		t.Fatal(err)
	}
	names := func(cookie *http.Cookie) []string {
		t.Helper()
		response := f.request(http.MethodGet, "/api/v1/imports?limit=50", nil, cookie, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("history %d %s", response.Code, response.Body.String())
		}
		var page struct {
			Items []struct {
				OriginalName string `json:"original_name"`
			} `json:"items"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		var result []string
		for _, item := range page.Items {
			result = append(result, item.OriginalName)
		}
		return result
	}
	if got := names(f.reader); len(got) != 1 || got[0] != "mine.epub" {
		t.Fatalf("reader history = %v", got)
	}
	if got := names(f.other); len(got) != 1 || got[0] != "theirs.epub" {
		t.Fatalf("other history = %v", got)
	}
	if got := names(f.admin); len(got) != 1 || got[0] != "public.epub" {
		t.Fatalf("admin history = %v", got)
	}
}

func TestImportHistorySearchBookStateAndUploader(t *testing.T) {
	f, _, _ := importFixture(t, 1<<20)
	for _, statement := range []string{
		`INSERT INTO import_jobs (id, source, library_id, user_id, original_name, status, book_id, created_at, finished_at) VALUES
			(1, 'upload', 10, 1, 'visible.epub', 'imported', 101, 1000, 1100),
			(2, 'upload', 10, 1, 'deleted.epub', 'imported', 102, 2000, 2100),
			(3, 'upload', 10, 2, 'reader.epub', 'failed', NULL, 3000, NULL),
			(4, 'upload', 10, 1, 'secret.epub', 'imported', 103, 4000, 4100),
			(5, 'upload', 10, 1, 'purged.epub', 'imported', NULL, 5000, 5100)`,
		`UPDATE books SET deleted_at = 2200 WHERE id = 102`,
	} {
		if _, err := f.db.Writer.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}

	type historyItem struct {
		BookID      *int64  `json:"book_id"`
		BookTitle   *string `json:"book_title"`
		BookDeleted bool    `json:"book_deleted"`
		UploadedBy  *string `json:"uploaded_by"`
	}
	type historyPage struct {
		Items []historyItem `json:"items"`
	}
	fetch := func(search string) historyPage {
		t.Helper()
		response := f.request(http.MethodGet, "/api/v1/imports?limit=50&q="+search, nil, f.admin, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("search %q: %d %s", search, response.Code, response.Body.String())
		}
		var page historyPage
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		return page
	}

	visible := fetch("visible")
	if len(visible.Items) != 1 || visible.Items[0].BookID == nil || *visible.Items[0].BookID != 101 ||
		visible.Items[0].BookTitle == nil || *visible.Items[0].BookTitle != "Visible" || visible.Items[0].BookDeleted ||
		visible.Items[0].UploadedBy == nil || *visible.Items[0].UploadedBy != "admin" {
		t.Fatalf("visible book: %+v", visible)
	}

	deleted := fetch("deleted")
	if len(deleted.Items) != 1 || deleted.Items[0].BookID != nil || deleted.Items[0].BookTitle == nil ||
		*deleted.Items[0].BookTitle != "Hidden" || !deleted.Items[0].BookDeleted ||
		deleted.Items[0].UploadedBy == nil || *deleted.Items[0].UploadedBy != "admin" {
		t.Fatalf("deleted book: %+v", deleted)
	}

	purged := fetch("purged")
	if len(purged.Items) != 1 || purged.Items[0].BookID != nil || purged.Items[0].BookTitle != nil ||
		!purged.Items[0].BookDeleted {
		t.Fatalf("purged book: %+v", purged)
	}

	reader := fetch("reader")
	if len(reader.Items) != 1 || reader.Items[0].UploadedBy == nil || *reader.Items[0].UploadedBy != "reader" {
		t.Fatalf("uploader search: %+v", reader)
	}

	if byID := fetch("3"); len(byID.Items) != 1 {
		t.Fatalf("job ID search: %+v", byID)
	}

	secret := fetch("secret")
	if len(secret.Items) != 1 || secret.Items[0].BookID != nil || secret.Items[0].BookTitle != nil || secret.Items[0].BookDeleted {
		t.Fatalf("hidden book leaked metadata: %+v", secret)
	}

	if none := fetch("absent"); len(none.Items) != 0 {
		t.Fatalf("unexpected matches: %+v", none)
	}
	long := f.request(http.MethodGet, "/api/v1/imports?q="+strings.Repeat("x", 257), nil, f.admin, nil)
	if long.Code != http.StatusBadRequest {
		t.Fatalf("long search: %d %s", long.Code, long.Body.String())
	}
}

func TestImportHistoryOwnerEditorScoping(t *testing.T) {
	f, _, _ := importFixture(t, 1<<20)
	for _, statement := range []string{
		`UPDATE library_access SET role = 'editor' WHERE library_id = 10 AND user_id = 2`,
		`INSERT INTO import_jobs (id, source, library_id, user_id, original_name, status, created_at) VALUES
			(1, 'upload', 10, 1, 'admin.epub', 'failed', 1000),
			(2, 'upload', 10, 2, 'editor.epub', 'failed', 2000)`,
	} {
		if _, err := f.db.Writer.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	type page struct {
		Items []struct {
			OriginalName string `json:"original_name"`
		} `json:"items"`
	}
	fetch := func(cookie *http.Cookie) page {
		t.Helper()
		response := f.request(http.MethodGet, "/api/v1/imports?limit=50", nil, cookie, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("history %d %s", response.Code, response.Body.String())
		}
		var result page
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	editor := fetch(f.reader)
	if len(editor.Items) != 1 || editor.Items[0].OriginalName != "editor.epub" {
		t.Fatalf("editor history %+v", editor)
	}
	admin := fetch(f.admin)
	if len(admin.Items) != 2 {
		t.Fatalf("admin history %+v", admin)
	}
	body, contentType := multipartBody(t, uploadPart{name: "library_id", data: "10"},
		uploadPart{name: "file", filename: "direct.fb2", data: `<FictionBook/>`})
	// Readers submit into the review sandbox instead of importing directly.
	if response := f.request(http.MethodPost, "/api/v1/uploads", bytes.NewReader(body), f.reader, map[string]string{"Content-Type": contentType}); response.Code != http.StatusAccepted {
		t.Fatalf("reader submission %d %s", response.Code, response.Body.String())
	}
}

func TestImportHTTPStreamingLimitAndTruncation(t *testing.T) {
	f, _, root := importFixture(t, 4096)
	reader, writer := io.Pipe()
	multipartWriter := multipart.NewWriter(writer)
	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		defer writer.Close()
		if err := multipartWriter.WriteField("library_id", "10"); err != nil {
			return
		}
		file, err := multipartWriter.CreateFormFile("file", "large.fb2")
		if err != nil {
			return
		}
		if _, err := io.Copy(file, strings.NewReader(strings.Repeat("x", 16384))); err != nil {
			return
		}
		_ = multipartWriter.Close()
	}()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/uploads", reader)
	request.ContentLength = -1
	request.AddCookie(f.admin)
	request.Header.Set("Content-Type", multipartWriter.FormDataContentType())
	response := httptest.NewRecorder()
	f.router.ServeHTTP(response, request)
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	<-writeDone
	if response.Code != 413 {
		t.Fatalf("streamed limit %d %s", response.Code, response.Body.String())
	}
	body, contentType := multipartBody(t, uploadPart{name: "library_id", data: "10"}, uploadPart{name: "file", filename: "bad.fb2", data: "content"})
	truncated := f.request(http.MethodPost, "/api/v1/uploads", bytes.NewReader(body[:len(body)-20]), f.admin, map[string]string{"Content-Type": contentType})
	if truncated.Code != 400 {
		t.Fatalf("truncated %d %s", truncated.Code, truncated.Body.String())
	}
	entries, err := os.ReadDir(filepath.Join(root, "tmp"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			t.Errorf("leaked temporary %s", entry.Name())
		}
	}
}

func TestUploadReviewFlowHTTP(t *testing.T) {
	f, service, _ := importFixture(t, 1<<20)
	submit := func(title string) int64 {
		t.Helper()
		body, kind := multipartBody(t,
			uploadPart{name: "library_id", data: "10"},
			uploadPart{name: "file", filename: title + ".fb2",
				data: `<FictionBook><description><title-info><book-title>` + title + `</book-title></title-info></description></FictionBook>`})
		response := f.request(http.MethodPost, "/api/v1/uploads", bytes.NewReader(body), f.reader, map[string]string{"Content-Type": kind})
		if response.Code != http.StatusAccepted {
			t.Fatalf("submit %s = %d %s", title, response.Code, response.Body.String())
		}
		var accepted struct {
			Submission struct {
				ID int64 `json:"id"`
			} `json:"submission"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &accepted); err != nil || accepted.Submission.ID < 1 {
			t.Fatalf("submission body = %s (%v)", response.Body.String(), err)
		}
		return accepted.Submission.ID
	}

	approved := submit("Approved")
	rejected := submit("Rejected")

	// Pending content stays out of the catalog and is invisible to readers.
	var books int
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM books WHERE title IN ('Approved','Rejected')`).Scan(&books); err != nil || books != 0 {
		t.Fatalf("pending submissions created %d books, %v", books, err)
	}
	if response := f.request(http.MethodGet, "/api/v1/admin/uploads/submissions", nil, f.reader, nil); response.Code != http.StatusForbidden {
		t.Fatalf("reader review queue = %d", response.Code)
	}

	if response := f.request(http.MethodPost, fmt.Sprintf("/api/v1/admin/uploads/submissions/%d/approve", approved), nil, f.admin, nil); response.Code != http.StatusAccepted {
		t.Fatalf("approve = %d %s", response.Code, response.Body.String())
	}
	if response := f.request(http.MethodPost, fmt.Sprintf("/api/v1/admin/uploads/submissions/%d/reject", rejected),
		strings.NewReader(`{"reason":"Not for this library"}`), f.admin, map[string]string{"Content-Type": "application/json"}); response.Code != http.StatusOK {
		t.Fatalf("reject = %d %s", response.Code, response.Body.String())
	}

	if err := service.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var addedBy int64
		err := f.db.Reader.QueryRow(`SELECT added_by FROM books WHERE title='Approved'`).Scan(&addedBy)
		if err == nil {
			if addedBy != 2 {
				t.Fatalf("approved book added_by = %d, want submitter 2", addedBy)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM books WHERE title='Rejected'`).Scan(&books); err != nil || books != 0 {
		t.Fatalf("rejected submission created a book: %d, %v", books, err)
	}
	// Rejected submissions can be deleted with their sandbox file.
	if response := f.request(http.MethodDelete, fmt.Sprintf("/api/v1/admin/uploads/submissions/%d", rejected), nil, f.admin, nil); response.Code != http.StatusNoContent {
		t.Fatalf("delete rejected submission = %d %s", response.Code, response.Body.String())
	}
	var rows int
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM bookheap_items WHERE id = ?`, rejected).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("deleted submission rows = %d, %v", rows, err)
	}
	var messages int
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM message_recipients WHERE user_id = 2`).Scan(&messages); err != nil || messages < 2 {
		t.Fatalf("submitter messages = %d, %v", messages, err)
	}
}
