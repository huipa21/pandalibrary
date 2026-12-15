package cloud

import (
	"bytes"
	"context"
	"crypto/rand"
	"net/http"
	"net/url"
	"os"
	"testing"
)

// TestBridgeEndToEnd runs the whole pipeline against a real WebDAV bridge
// (OpenList, Alist, rclone serve webdav, Nextcloud, ...). It is skipped unless
// an URL is provided, so the normal suite stays hermetic:
//
//	PANDA_CLOUD_E2E_URL=http://127.0.0.1:5244/dav/books \
//	PANDA_CLOUD_E2E_USER=admin PANDA_CLOUD_E2E_PASS=secret \
//	go test ./internal/cloud -run TestBridgeEndToEnd -v
//
// The target mount must already exist on the bridge; the test creates and then
// removes every object it writes.
func TestBridgeEndToEnd(t *testing.T) {
	raw := os.Getenv("PANDA_CLOUD_E2E_URL")
	if raw == "" {
		t.Skip("set PANDA_CLOUD_E2E_URL to run against a real WebDAV bridge")
	}
	base, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse PANDA_CLOUD_E2E_URL: %v", err)
	}
	user, pass := os.Getenv("PANDA_CLOUD_E2E_USER"), os.Getenv("PANDA_CLOUD_E2E_PASS")

	content := make([]byte, 96<<10)
	if _, err := rand.Read(content); err != nil {
		t.Fatal(err)
	}
	fixture := newCloudFixture(t, http.NotFoundHandler())
	bridge := newClient(base, user, pass)
	fixture.service.clients["onedrive"] = bridge

	ctx := context.Background()
	sha := seedBook(t, fixture, content)
	t.Cleanup(func() { _ = bridge.Delete(context.Background(), "files/"+sha[:2]+"/"+sha+".epub") })

	if err := fixture.service.Sync(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}
	body, _, err := bridge.Get(ctx, "files/"+sha[:2]+"/"+sha+".epub")
	if err != nil {
		t.Fatalf("read back from the bridge: %v", err)
	}
	remote := new(bytes.Buffer)
	if _, err := remote.ReadFrom(body); err != nil {
		t.Fatal(err)
	}
	_ = body.Close()
	if !bytes.Equal(remote.Bytes(), content) {
		t.Fatalf("bridge holds %d bytes, want %d identical bytes", remote.Len(), len(content))
	}

	if err := fixture.service.Sweep(ctx); err != nil {
		t.Fatalf("sweep: %v", err)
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
	restored := new(bytes.Buffer)
	if _, err := restored.ReadFrom(file); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(restored.Bytes(), content) {
		t.Fatalf("restored %d bytes, want %d identical bytes", restored.Len(), len(content))
	}
}
