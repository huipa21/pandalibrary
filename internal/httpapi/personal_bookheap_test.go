package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/bookheap"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/importer"
)

// httpFakeQuota is a private-shelf quota checker that can be made to fail.
type httpFakeQuota struct {
	err   error
	calls int
}

func (q *httpFakeQuota) CheckPersonal(context.Context, *sql.Tx, int64, int64, int64, int64, int64) error {
	q.calls++
	return q.err
}

// httpQuotaError reports a quota failure in the shape writeQuotaProblem expects.
type httpQuotaError struct{ resource string }

func (e *httpQuotaError) Error() string { return "quota exceeded: " + e.resource }

func (e *httpQuotaError) QuotaExceeded() (string, int64, int64, int64) {
	return e.resource, 10, 10, 1
}

type personalBookheapHTTPFixture struct {
	catalogHTTPFixture
	heap     *bookheap.Service
	dir      string
	catalog  *catalog.Service
	importer *importer.Service
	quota    *httpFakeQuota
}

func newPersonalBookheapHTTPFixture(t *testing.T) personalBookheapHTTPFixture {
	t.Helper()
	f := newCatalogHTTPFixture(t)
	root := t.TempDir()
	blobs, err := blobstore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	catalogService, err := catalog.NewService(f.db.Writer, f.db.Reader, blobs)
	if err != nil {
		t.Fatal(err)
	}
	quota := &httpFakeQuota{}
	importService, err := importer.New(importer.Options{Writer: f.db.Writer, Reader: f.db.Reader, Blobs: blobs, Catalog: catalogService,
		DataDir: root, DropDir: filepath.Join(root, "drop"), MaxBytes: 1 << 20, Logger: logger, Quota: quota})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "bookheap")
	service, err := bookheap.New(bookheap.Options{Writer: f.db.Writer, Reader: f.db.Reader, Blobs: blobs, Dir: dir,
		MaxBytes: 1 << 20, Logger: logger, Importer: importService, Catalog: catalogService, Quota: quota})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := importService.Stop(ctx); err != nil {
			t.Error(err)
		}
		if err := service.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	authentication, err := auth.NewService(context.Background(), f.db.Writer, f.db.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	f.router, err = NewRouter(RouterOptions{Database: f.db.Reader, Ready: func() bool { return true }, Logger: logger, MaxBodyBytes: 2 << 20,
		Assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}},
		Mounts: []Mount{
			BookheapMount(service, catalogService, authentication, logger),
			PersonalBookheapMount(service, catalogService, authentication, logger),
		}})
	if err != nil {
		t.Fatal(err)
	}
	return personalBookheapHTTPFixture{catalogHTTPFixture: f, heap: service, dir: dir, catalog: catalogService, importer: importService, quota: quota}
}

func (f personalBookheapHTTPFixture) personalUpload(t *testing.T, cookie *http.Cookie, name string) *http.Response {
	t.Helper()
	body, contentType := multipartBody(t, uploadPart{name: "file", filename: name, data: heapEPUB(t, name)})
	return f.request(http.MethodPost, "/api/v1/me/private-shelf/heap/files", bytes.NewReader(body), cookie,
		map[string]string{"Content-Type": contentType}).Result()
}

func TestPersonalBookheapHTTPUploadListAssign(t *testing.T) {
	f := newPersonalBookheapHTTPFixture(t)
	ctx := context.Background()
	upload := f.personalUpload(t, f.reader, "Mine.epub")
	if upload.StatusCode != http.StatusCreated {
		t.Fatalf("upload %d: %s", upload.StatusCode, upload.Status)
	}
	uploaded := decodeBody[map[string]map[string]any](t, upload)
	uploadedItem := uploaded["item"]
	itemID := int64(uploadedItem["id"].(float64))
	var visibility string
	if err := f.db.Reader.QueryRow(`SELECT visibility FROM bookheap_items WHERE id = ?`, itemID).Scan(&visibility); err != nil || visibility != "private" {
		t.Fatalf("visibility=%q err=%v", visibility, err)
	}

	list := f.request(http.MethodGet, "/api/v1/me/private-shelf/heap/items", nil, f.reader, nil)
	var page struct {
		Total int64            `json:"total"`
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || list.Code != http.StatusOK || page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("list %d %s", list.Code, list.Body.String())
	}
	for _, item := range []map[string]any{uploadedItem, page.Items[0]} {
		coverURL, ok := item["cover_url"].(string)
		if !ok || !strings.HasPrefix(coverURL, "/api/v1/me/private-shelf/heap/items/") {
			t.Fatalf("private cover_url = %v", item["cover_url"])
		}
	}

	adminList := decodeBody[map[string]any](t, f.request(http.MethodGet, "/api/v1/me/private-shelf/heap/items", nil, f.admin, nil).Result())
	if adminList["total"] != float64(0) {
		t.Fatalf("admin personal list %v", adminList)
	}
	if response := f.request(http.MethodGet, "/api/v1/admin/bookheap/items/"+strconv.FormatInt(itemID, 10), nil, f.admin, nil); response.Code != http.StatusNotFound {
		t.Fatalf("admin read personal item %d", response.Code)
	}

	shelf, err := f.catalog.CreateShelf(ctx, catalog.Viewer{UserID: 2}, catalog.ShelfInput{Kind: "private", Name: "Mine"})
	if err != nil {
		t.Fatal(err)
	}
	if rejected := f.request(http.MethodPost, "/api/v1/me/private-shelf/heap/assign",
		strings.NewReader(fmt.Sprintf(`{"ids":[%d],"library_id":10}`, itemID)), f.reader,
		map[string]string{"Content-Type": "application/json"}); rejected.Code != http.StatusBadRequest {
		t.Fatalf("library_id must be rejected: %d %s", rejected.Code, rejected.Body)
	}
	assign := f.request(http.MethodPost, "/api/v1/me/private-shelf/heap/assign",
		strings.NewReader(fmt.Sprintf(`{"ids":[%d],"shelf_ids":[%d]}`, itemID, shelf.ID)), f.reader,
		map[string]string{"Content-Type": "application/json"})
	if assign.Code != http.StatusAccepted {
		t.Fatalf("assign %d %s", assign.Code, assign.Body)
	}
	results := decodeBody[map[string][]map[string]any](t, assign.Result())["results"]
	if len(results) != 1 || results[0]["ok"] != true || results[0]["import_job_id"] == nil {
		t.Fatalf("results %v", results)
	}

	if err := f.importer.Start(ctx); err != nil {
		t.Fatal(err)
	}
	personalID, err := f.catalog.PersonalLibraryID(ctx, catalog.Viewer{UserID: 2})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		var owner sql.NullInt64
		var imported string
		err := f.db.Reader.QueryRow(`SELECT owner_id, visibility FROM books WHERE library_id = ?`, personalID).Scan(&owner, &imported)
		if err == nil {
			if !owner.Valid || owner.Int64 != 2 || imported != "private" {
				t.Fatalf("imported book owner=%+v visibility=%q", owner, imported)
			}
			break
		}
		if err.Error() != "sql: no rows in result set" {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("personal import did not finish: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPersonalBookheapHTTPQuota(t *testing.T) {
	f := newPersonalBookheapHTTPFixture(t)
	f.quota.err = &httpQuotaError{resource: "files"}
	response := f.personalUpload(t, f.reader, "TooBig.epub")
	if response.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("quota upload %d %s", response.StatusCode, response.Body)
	}
	problem := decodeBody[map[string]any](t, response)
	if problem["code"] != "quota_exceeded" || problem["resource"] != "files" {
		t.Fatalf("problem %v", problem)
	}
}
