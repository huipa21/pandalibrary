package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/backup"
	"pandalibrary/internal/config"
	"pandalibrary/internal/maintenance"

	"github.com/go-chi/chi/v5"
)

const testBackupPassphrase = "correct horse battery staple"

func TestBackupsAdminAPIAndStagedRestore(t *testing.T) {
	ctx := context.Background()
	databases := openHTTPTestDatabase(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	authentication, err := auth.NewService(ctx, databases.Writer, databases.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(".", ".backup-http-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	for _, root := range []string{"files", "covers", "assets", "tmp", "bookheap", "drop"} {
		if err := os.MkdirAll(filepath.Join(dir, root), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	service, err := backup.New(config.Config{DataDir: dir}, databases.Writer, &sync.RWMutex{})
	if err != nil {
		t.Fatal(err)
	}
	cookies := map[string]*http.Cookie{}
	for i, role := range []string{"admin", "user"} {
		if _, err := databases.Writer.Exec(`INSERT INTO users (id,username,password_hash,role,locale,created_at,updated_at) VALUES (?,?,'test',?,'en',1,1)`, i+1, role, role); err != nil {
			t.Fatal(err)
		}
		token := strings.Repeat(string(rune('a'+i)), 43)
		hash := sha256.Sum256([]byte(token))
		now := time.Now().UnixMilli()
		if _, err := databases.Writer.Exec(`INSERT INTO sessions (token_hash,user_id,created_at,expires_at,last_seen_at) VALUES (?,?,?,?,?)`, hash[:], i+1, now, now+3600000, now); err != nil {
			t.Fatal(err)
		}
		cookies[role] = &http.Cookie{Name: sessionCookieName, Value: token}
	}
	router := chi.NewRouter()
	protection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	mode, err := maintenance.Open(dir, logger)
	if err != nil {
		t.Fatal(err)
	}
	BackupMount(service, mode, authentication, logger)(router, protection)
	base := "/api/v1/admin/backups"
	for _, route := range []struct{ method, path string }{
		{"GET", base}, {"POST", base}, {"GET", base + "/full-test.tar.gz"}, {"POST", base + "/restore"},
		{"POST", base + "/apply"}, {"DELETE", base + "/restore"},
		{"DELETE", base + "/full-test.tar.gz"},
	} {
		requireProblem(t, authRequest(t, router, route.method, route.path, nil, nil), http.StatusUnauthorized)
		requireProblem(t, authRequest(t, router, route.method, route.path, nil, cookies["user"]), http.StatusForbidden)
	}
	for _, path := range []string{base, base + "/restore", base + "/apply"} {
		request := httptest.NewRequest(http.MethodPost, path, nil)
		request.AddCookie(cookies["admin"])
		request.Header.Set("Origin", "https://evil.example")
		request.Header.Set("Sec-Fetch-Site", "cross-site")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		requireProblem(t, response, http.StatusForbidden)
	}
	for _, path := range []string{base + "/full-test.tar.gz", base + "/restore"} {
		deleteRequest := httptest.NewRequest(http.MethodDelete, path, nil)
		deleteRequest.AddCookie(cookies["admin"])
		deleteRequest.Header.Set("Origin", "https://evil.example")
		deleteRequest.Header.Set("Sec-Fetch-Site", "cross-site")
		deleteResponse := httptest.NewRecorder()
		router.ServeHTTP(deleteResponse, deleteRequest)
		requireProblem(t, deleteResponse, http.StatusForbidden)
	}
	requireProblem(t, authRequest(t, router, http.MethodPost, base, map[string]string{}, cookies["admin"]), http.StatusBadRequest)
	requireProblem(t, authRequest(t, router, http.MethodPost, base, map[string]string{
		"passphrase": "short",
	}, cookies["admin"]), http.StatusBadRequest)
	created := authRequest(t, router, http.MethodPost, base, map[string]string{
		"passphrase": testBackupPassphrase,
	}, cookies["admin"])
	if created.Code != http.StatusAccepted || !strings.Contains(created.Body.String(), `"accepted"`) {
		t.Fatalf("create = %d %s", created.Code, created.Body.String())
	}
	var info backup.Info
	deadline := time.Now().Add(30 * time.Second)
	for {
		list := authRequest(t, router, http.MethodGet, base, nil, cookies["admin"])
		if list.Code != http.StatusOK {
			t.Fatalf("list = %d %s", list.Code, list.Body.String())
		}
		var payload struct {
			Backups  []backup.Info   `json:"backups"`
			Progress backup.Progress `json:"progress"`
		}
		if err := json.Unmarshal(list.Body.Bytes(), &payload); err != nil {
			t.Fatalf("list body = %s, %v", list.Body.String(), err)
		}
		if len(payload.Backups) == 1 && payload.Progress.State == backup.StateCompleted {
			info = payload.Backups[0]
			break
		}
		if payload.Progress.State == backup.StateFailed {
			t.Fatalf("create failed: %+v", payload.Progress)
		}
		if time.Now().After(deadline) {
			t.Fatalf("create did not finish: %+v", payload.Progress)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if info.SizeBytes <= 0 || !info.Encrypted || !strings.HasSuffix(info.Name, backup.EncryptedSuffix) || info.Set == "" {
		t.Fatalf("created backup = %+v", info)
	}
	list := authRequest(t, router, http.MethodGet, base, nil, cookies["admin"])
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), info.Name) ||
		!strings.Contains(list.Body.String(), `"restore_pending":false`) {
		t.Fatalf("list = %d %s", list.Code, list.Body.String())
	}
	media := authRequest(t, router, http.MethodGet, base+"/media/"+info.Set, nil, cookies["admin"])
	if media.Code != http.StatusOK || media.Header().Get("Content-Type") != "application/x-tar" ||
		media.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("media = %d %s", media.Code, media.Header())
	}
	ranged := httptest.NewRequest(http.MethodGet, base+"/media/"+info.Set, nil)
	ranged.Header.Set("Range", "bytes=0-99")
	ranged.AddCookie(cookies["admin"])
	rangedResponse := httptest.NewRecorder()
	router.ServeHTTP(rangedResponse, ranged)
	if rangedResponse.Code != http.StatusPartialContent || rangedResponse.Body.Len() != 100 {
		t.Fatalf("media range = %d %d bytes", rangedResponse.Code, rangedResponse.Body.Len())
	}
	requireProblem(t, authRequest(t, router, http.MethodGet, base+"/media/0123456789abcdef0123456789abcdef?part=2", nil, cookies["admin"]), http.StatusNotFound)
	download := authRequest(t, router, http.MethodGet, base+"/"+info.Name, nil, cookies["admin"])
	if download.Code != http.StatusOK || download.Header().Get("Content-Type") != "application/octet-stream" ||
		!strings.Contains(download.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("download = %d %s", download.Code, download.Body.String())
	}
	requireProblem(t, authRequest(t, router, http.MethodGet, base+"/full-missing.tar.gz", nil, cookies["admin"]), http.StatusNotFound)
	requireProblem(t, authRequest(t, router, http.MethodPost, base+"/restore", map[string]any{
		"name": info.Name, "confirm": true, "passphrase": "wrong passphrase value",
	}, cookies["admin"]), http.StatusBadRequest)
	requireProblem(t, authRequest(t, router, http.MethodPost, base+"/restore", map[string]any{
		"name": info.Name, "confirm": false, "passphrase": testBackupPassphrase,
	}, cookies["admin"]), http.StatusBadRequest)
	requireProblem(t, authRequest(t, router, http.MethodPost, base+"/restore", map[string]any{
		"name": info.Name, "confirm": true,
	}, cookies["admin"]), http.StatusBadRequest)
	restored := authRequest(t, router, http.MethodPost, base+"/restore", map[string]any{
		"name": info.Name, "confirm": true, "passphrase": testBackupPassphrase,
	}, cookies["admin"])
	if restored.Code != http.StatusAccepted || !strings.Contains(restored.Body.String(), `"restart_required":true`) ||
		!strings.Contains(restored.Body.String(), `"status":"staged"`) {
		t.Fatalf("restore = %d %s", restored.Code, restored.Body.String())
	}
	requireProblem(t, authRequest(t, router, http.MethodPost, base+"/restore", map[string]any{
		"name": info.Name, "confirm": true, "passphrase": testBackupPassphrase,
	}, cookies["admin"]), http.StatusConflict)
	pendingMeta := filepath.Join(service.DataDir, "backups", ".pending-restore.json")
	pendingDB := filepath.Join(service.DataDir, "backups", ".pending-restore.db")
	if err := errors.Join(os.Remove(pendingMeta), os.Remove(pendingDB)); err != nil {
		t.Fatal(err)
	}
	for _, valid := range []bool{false, true} {
		var buffer bytes.Buffer
		writer := multipart.NewWriter(&buffer)
		if err := writer.WriteField("confirm", "true"); err != nil {
			t.Fatal(err)
		}
		if err := writer.WriteField("passphrase", testBackupPassphrase); err != nil {
			t.Fatal(err)
		}
		part, err := writer.CreateFormFile("file", "backup.tar.gz.age")
		if err != nil {
			t.Fatal(err)
		}
		if valid {
			_, err = part.Write(download.Body.Bytes())
		} else {
			_, err = part.Write([]byte("invalid"))
		}
		if err := errors.Join(err, writer.Close()); err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, base+"/restore", &buffer)
		request.Header.Set("Content-Type", writer.FormDataContentType())
		request.AddCookie(cookies["admin"])
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		expected := http.StatusBadRequest
		if valid {
			expected = http.StatusAccepted
		}
		if response.Code != expected {
			t.Fatalf("upload valid=%v: %d %s", valid, response.Code, response.Body.String())
		}
	}
	list = authRequest(t, router, http.MethodGet, base, nil, cookies["admin"])
	if !strings.Contains(list.Body.String(), `"restart_required":true`) {
		t.Fatalf("pending restore not reported: %s", list.Body.String())
	}
	requireProblem(t, authRequest(t, router, http.MethodDelete, base+"/full-missing.tar.gz", nil, cookies["admin"]), http.StatusNotFound)
	requireProblem(t, authRequest(t, router, http.MethodDelete, base+"/.pending-restore.tar.gz", nil, cookies["admin"]), http.StatusBadRequest)
	if _, err := os.Lstat(pendingDB); err != nil {
		t.Fatalf("invalid delete touched the staged restore: %v", err)
	}
	deleted := authRequest(t, router, http.MethodDelete, base+"/"+info.Name, nil, cookies["admin"])
	if deleted.Code != http.StatusNoContent || deleted.Body.Len() != 0 {
		t.Fatalf("delete = %d %s", deleted.Code, deleted.Body.String())
	}
	requireProblem(t, authRequest(t, router, http.MethodGet, base+"/"+info.Name, nil, cookies["admin"]), http.StatusNotFound)
}

// TestBackupApplyAndDiscardStagedRestore covers the maintenance window a restore
// opens: apply schedules the restart, and discard closes only a restore window.
func TestBackupApplyAndDiscardStagedRestore(t *testing.T) {
	ctx := context.Background()
	databases := openHTTPTestDatabase(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	authentication, err := auth.NewService(ctx, databases.Writer, databases.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, root := range []string{"files", "covers", "assets", "tmp", "bookheap", "drop"} {
		if err := os.MkdirAll(filepath.Join(dir, root), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	service, err := backup.New(config.Config{DataDir: dir}, databases.Writer, &sync.RWMutex{})
	if err != nil {
		t.Fatal(err)
	}
	mode, err := maintenance.Open(dir, logger)
	if err != nil {
		t.Fatal(err)
	}
	cookies := map[string]*http.Cookie{}
	for i, role := range []string{"admin", "user"} {
		if _, err := databases.Writer.Exec(`INSERT INTO users (id,username,password_hash,role,locale,created_at,updated_at) VALUES (?,?,'test',?,'en',1,1)`, i+1, role, role); err != nil {
			t.Fatal(err)
		}
		token := strings.Repeat(string(rune('m'+i)), 43)
		hash := sha256.Sum256([]byte(token))
		now := time.Now().UnixMilli()
		if _, err := databases.Writer.Exec(`INSERT INTO sessions (token_hash,user_id,created_at,expires_at,last_seen_at) VALUES (?,?,?,?,?)`, hash[:], i+1, now, now+3600000, now); err != nil {
			t.Fatal(err)
		}
		cookies[role] = &http.Cookie{Name: sessionCookieName, Value: token}
	}
	router := chi.NewRouter()
	protection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	BackupMount(service, mode, authentication, logger)(router, protection)
	base := "/api/v1/admin/backups"

	// Nothing is staged yet, and an empty body means the default delay.
	requireProblem(t, authRequest(t, router, http.MethodPost, base+"/apply", nil, cookies["admin"]), http.StatusConflict)
	noRestore := authRequest(t, router, http.MethodPost, base+"/apply", map[string]any{}, cookies["admin"])
	requireProblem(t, noRestore, http.StatusConflict)
	if !strings.Contains(noRestore.Body.String(), "No restore is staged.") {
		t.Fatalf("apply without a staged restore: %s", noRestore.Body.String())
	}
	for _, body := range []map[string]any{
		{"restart_in_seconds": -1},
		{"restart_in_seconds": maxRestartSeconds + 1},
		{"delay": 5},
	} {
		requireProblem(t, authRequest(t, router, http.MethodPost, base+"/apply", body, cookies["admin"]), http.StatusBadRequest)
	}

	// A quarantined rejection is reported by the list even with nothing staged.
	if err := service.Quarantine(errors.New("staged restore rejected at startup")); err != nil {
		t.Fatal(err)
	}
	list := authRequest(t, router, http.MethodGet, base, nil, cookies["admin"])
	if !strings.Contains(list.Body.String(), `"restore_error":"staged restore rejected at startup"`) ||
		!strings.Contains(list.Body.String(), `"restore_failed_at"`) {
		t.Fatalf("failure record not reported: %s", list.Body.String())
	}
	if err := service.ClearFailure(); err != nil {
		t.Fatal(err)
	}

	info, err := service.Create(ctx, testBackupPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	stage := func() {
		t.Helper()
		file, err := service.Open(info.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.Stage(ctx, file, testBackupPassphrase); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	stage()

	applied := authRequest(t, router, http.MethodPost, base+"/apply", map[string]any{"restart_in_seconds": 5}, cookies["admin"])
	if applied.Code != http.StatusAccepted || !strings.Contains(applied.Body.String(), `"status":"restarting"`) ||
		!strings.Contains(applied.Body.String(), `"restart_in_seconds":5`) ||
		!strings.Contains(applied.Body.String(), `"restart_at":"`) {
		t.Fatalf("apply = %d %s", applied.Code, applied.Body.String())
	}
	state := mode.State()
	if !state.Enabled || state.Reason != maintenance.ReasonRestore {
		t.Fatalf("mode after apply = %+v", state)
	}
	if !state.RestartsAt.After(time.Now()) || state.RestartsAt.After(time.Now().Add(10*time.Second)) {
		t.Fatalf("restarts_at after apply = %v", state.RestartsAt)
	}
	list = authRequest(t, router, http.MethodGet, base, nil, cookies["admin"])
	if !strings.Contains(list.Body.String(), `"restore_pending":true`) ||
		!strings.Contains(list.Body.String(), `"restart_required":true`) {
		t.Fatalf("staged restore not reported after apply: %s", list.Body.String())
	}

	// Discarding a restore window also reopens the site.
	discarded := authRequest(t, router, http.MethodDelete, base+"/restore", nil, cookies["admin"])
	if discarded.Code != http.StatusNoContent || discarded.Body.Len() != 0 {
		t.Fatalf("discard = %d %s", discarded.Code, discarded.Body.String())
	}
	if pending, err := service.PendingStatus(); err != nil || pending {
		t.Fatalf("pending after discard = %v, %v", pending, err)
	}
	// Discard cancels the scheduled restart before deleting the stage and only
	// then reopens the site, so no ticker survives the request.
	state = mode.State()
	if !state.RestartsAt.IsZero() {
		t.Fatalf("restart still scheduled after discard: %+v", state)
	}
	if mode.Enabled() || state.Enabled || state.Reason != "" {
		t.Fatalf("maintenance still enabled after discard: %+v", state)
	}

	// A manual window is not closed by discarding a staged restore.
	stage()
	if err := mode.Enable(maintenance.ReasonManual); err != nil {
		t.Fatal(err)
	}
	discarded = authRequest(t, router, http.MethodDelete, base+"/restore", nil, cookies["admin"])
	if discarded.Code != http.StatusNoContent || discarded.Body.Len() != 0 {
		t.Fatalf("discard under manual maintenance = %d %s", discarded.Code, discarded.Body.String())
	}
	if pending, err := service.PendingStatus(); err != nil || pending {
		t.Fatalf("pending after manual discard = %v, %v", pending, err)
	}
	if state := mode.State(); !state.Enabled || state.Reason != maintenance.ReasonManual {
		t.Fatalf("manual window after discard = %+v", state)
	}
}
