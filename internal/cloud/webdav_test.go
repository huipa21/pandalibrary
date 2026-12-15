package cloud

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"golang.org/x/net/webdav"
)

// readStored reads a bridge-relative object through an os.Root, which refuses
// any path that resolves outside the temporary tree. A server answering with a
// hostile name therefore fails the test instead of reading the host filesystem.
func readStored(t *testing.T, rootDir, rel string) []byte {
	t.Helper()
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	content, err := root.ReadFile(rel)
	if err != nil {
		t.Fatalf("read uploaded object %q: %v", rel, err)
	}
	return content
}

// newWebDAVServer serves handler under /dav/books and requires the given
// credentials, mirroring how OpenList and Nextcloud guard their DAV endpoint.
func newWebDAVServer(t *testing.T, root, user, pass string) *httptest.Server {
	t.Helper()
	handler := &webdav.Handler{
		Prefix:     "/dav/books",
		FileSystem: webdav.Dir(root),
		LockSystem: webdav.NewMemLS(),
	}
	mux := http.NewServeMux()
	mux.Handle("/dav/books/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser, gotPass, ok := r.BasicAuth()
		if !ok || gotUser != user || gotPass != pass {
			w.Header().Set("WWW-Authenticate", `Basic realm="webdav"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func TestSyncPublishesToRealWebDAVServer(t *testing.T) {
	remote := t.TempDir()
	server := newWebDAVServer(t, remote, "reader", "secret")
	content := make([]byte, 128<<10)
	if _, err := rand.Read(content); err != nil {
		t.Fatal(err)
	}

	fixture := newCloudFixture(t, http.NotFoundHandler())
	base, err := url.Parse(server.URL + "/dav/books")
	if err != nil {
		t.Fatal(err)
	}
	fixture.service.clients["onedrive"] = newClient(base, "reader", "secret")

	sha := seedBook(t, fixture, content)
	if err := fixture.service.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}

	stored := readStored(t, remote, "files/"+sha[:2]+"/"+sha+".epub")
	if !bytes.Equal(stored, content) {
		t.Fatalf("uploaded %d bytes, want %d identical bytes", len(stored), len(content))
	}
	var status string
	if err := fixture.writer.QueryRowContext(context.Background(),
		`SELECT status FROM cloud_objects WHERE target = ?`, "onedrive").Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "done" {
		t.Fatalf("cloud_objects status = %q, want done", status)
	}
}

// TestTierRoundTripThroughRealWebDAVServer covers the whole lifecycle against a
// specification-conforming server: upload, evict once it is verifiably backed
// up, then fetch it back on demand.
func TestTierRoundTripThroughRealWebDAVServer(t *testing.T) {
	remote := t.TempDir()
	server := newWebDAVServer(t, remote, "reader", "secret")
	content := bytes.Repeat([]byte("round trip bytes "), 1024)

	fixture := newCloudFixture(t, http.NotFoundHandler())
	base, err := url.Parse(server.URL + "/dav/books")
	if err != nil {
		t.Fatal(err)
	}
	fixture.service.clients["onedrive"] = newClient(base, "reader", "secret")

	ctx := context.Background()
	sha := seedBook(t, fixture, content)
	if err := fixture.service.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	present, err := fixture.blobs.HasBook(sha, "epub")
	if err != nil {
		t.Fatal(err)
	}
	if present {
		t.Fatal("expected the mirrored blob to be evicted locally")
	}

	ready, err := fixture.service.Ensure(ctx, sha, "epub", int64(len(content)))
	if err != nil || !ready {
		t.Fatalf("Ensure = %v, %v; want a completed restore", ready, err)
	}
	file, err := fixture.blobs.OpenBook(sha, "epub")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	restored, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(restored, content) {
		t.Fatalf("restored %d bytes, want %d identical bytes", len(restored), len(content))
	}
}

func TestPutReportsMissingMountPoint(t *testing.T) {
	remote := t.TempDir()
	server := newWebDAVServer(t, remote, "reader", "secret")
	base, err := url.Parse(server.URL + "/dav/missing")
	if err != nil {
		t.Fatal(err)
	}
	bridge := newClient(base, "reader", "secret")
	err = bridge.Put(context.Background(), "files/ab/book.epub", bytes.NewReader([]byte("x")), 1)
	if err == nil {
		t.Fatal("expected an error for a mount point that does not exist")
	}
}

func TestPutRejectsBadCredentials(t *testing.T) {
	remote := t.TempDir()
	server := newWebDAVServer(t, remote, "reader", "secret")
	base, err := url.Parse(server.URL + "/dav/books")
	if err != nil {
		t.Fatal(err)
	}
	bridge := newClient(base, "reader", "wrong")
	if err := bridge.Put(context.Background(), "files/ab/book.epub", bytes.NewReader([]byte("x")), 1); err == nil {
		t.Fatal("expected an authentication failure")
	}
}
