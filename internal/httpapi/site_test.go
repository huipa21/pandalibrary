package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/maintenance"

	"github.com/go-chi/chi/v5"
)

type siteStatusBody struct {
	Maintenance struct {
		Enabled           bool   `json:"enabled"`
		Reason            string `json:"reason"`
		Since             string `json:"since"`
		RestartsInSeconds *int   `json:"restarts_in_seconds"`
		Message           string `json:"message"`
	} `json:"maintenance"`
}

func siteTestRouter(t *testing.T) (chi.Router, *maintenance.Mode, map[string]*http.Cookie) {
	t.Helper()
	ctx := context.Background()
	databases := openHTTPTestDatabase(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	authentication, err := auth.NewService(ctx, databases.Writer, databases.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	cookies := map[string]*http.Cookie{}
	for i, role := range []string{"admin", "user"} {
		if _, err := databases.Writer.Exec(`INSERT INTO users (id,username,password_hash,role,locale,created_at,updated_at) VALUES (?,?,'test',?,'en',1,1)`, i+1, role, role); err != nil {
			t.Fatal(err)
		}
		token := strings.Repeat(string(rune('s'+i)), 43)
		hash := sha256.Sum256([]byte(token))
		now := time.Now().UnixMilli()
		if _, err := databases.Writer.Exec(`INSERT INTO sessions (token_hash,user_id,created_at,expires_at,last_seen_at) VALUES (?,?,?,?,?)`, hash[:], i+1, now, now+3600000, now); err != nil {
			t.Fatal(err)
		}
		cookies[role] = &http.Cookie{Name: sessionCookieName, Value: token}
	}
	mode, err := maintenance.Open(t.TempDir(), logger)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	protection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	SiteMount(mode, authentication, logger)(router, protection)
	return router, mode, cookies
}

func decodeSiteStatus(t *testing.T, response *httptest.ResponseRecorder) siteStatusBody {
	t.Helper()
	var body siteStatusBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %s: %v", response.Body.String(), err)
	}
	return body
}

func TestSiteStatusIsPublicAndMaintenanceSwitchIsAdminOnly(t *testing.T) {
	router, mode, cookies := siteTestRouter(t)
	const adminPath = "/api/v1/admin/site/maintenance"

	// The public status is readable without a session and reports an open site.
	public := authRequest(t, router, http.MethodGet, "/api/v1/site", nil, nil)
	if public.Code != http.StatusOK || public.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("public site status = %d %v", public.Code, public.Header())
	}
	status := decodeSiteStatus(t, public)
	if status.Maintenance.Enabled || status.Maintenance.Reason != "" || status.Maintenance.Since != "" ||
		status.Maintenance.RestartsInSeconds != nil || status.Maintenance.Message != "" {
		t.Fatalf("open status described a maintenance window: %s", public.Body.String())
	}

	requireProblem(t, authRequest(t, router, http.MethodPut, adminPath, map[string]any{"enabled": true}, nil), http.StatusUnauthorized)
	requireProblem(t, authRequest(t, router, http.MethodPut, adminPath, map[string]any{"enabled": true}, cookies["user"]), http.StatusForbidden)
	crossSite := httptest.NewRequest(http.MethodPut, adminPath, strings.NewReader(`{"enabled":true}`))
	crossSite.Header.Set("Content-Type", "application/json")
	crossSite.AddCookie(cookies["admin"])
	crossSite.Header.Set("Origin", "https://evil.example")
	crossSite.Header.Set("Sec-Fetch-Site", "cross-site")
	crossSiteResponse := httptest.NewRecorder()
	router.ServeHTTP(crossSiteResponse, crossSite)
	requireProblem(t, crossSiteResponse, http.StatusForbidden)
	if mode.Enabled() {
		t.Fatal("maintenance was enabled by a rejected request")
	}

	// Enabling closes the site and reports the manual reason.
	enabled := authRequest(t, router, http.MethodPut, adminPath, map[string]any{"enabled": true}, cookies["admin"])
	if enabled.Code != http.StatusOK {
		t.Fatalf("enable = %d %s", enabled.Code, enabled.Body.String())
	}
	status = decodeSiteStatus(t, enabled)
	if !status.Maintenance.Enabled || status.Maintenance.Reason != maintenance.ReasonManual || status.Maintenance.Since == "" {
		t.Fatalf("enable response = %s", enabled.Body.String())
	}
	status = decodeSiteStatus(t, authRequest(t, router, http.MethodGet, "/api/v1/site", nil, nil))
	if !status.Maintenance.Enabled || status.Maintenance.Reason != maintenance.ReasonManual {
		t.Fatalf("status after enable = %+v", status.Maintenance)
	}

	// A scheduled restart adds the countdown to the status.
	if err := mode.ScheduleRestart(time.Now().UTC().Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	status = decodeSiteStatus(t, authRequest(t, router, http.MethodGet, "/api/v1/site", nil, nil))
	if status.Maintenance.RestartsInSeconds == nil ||
		*status.Maintenance.RestartsInSeconds < 29 || *status.Maintenance.RestartsInSeconds > 30 {
		t.Fatalf("countdown = %v", status.Maintenance.RestartsInSeconds)
	}

	// Disabling reopens the site and drops the scheduled restart.
	disabled := authRequest(t, router, http.MethodPut, adminPath, map[string]any{"enabled": false}, cookies["admin"])
	if disabled.Code != http.StatusOK {
		t.Fatalf("disable = %d %s", disabled.Code, disabled.Body.String())
	}
	status = decodeSiteStatus(t, disabled)
	if status.Maintenance.Enabled || status.Maintenance.Reason != "" {
		t.Fatalf("disable response = %s", disabled.Body.String())
	}
	status = decodeSiteStatus(t, authRequest(t, router, http.MethodGet, "/api/v1/site", nil, nil))
	if status.Maintenance.Enabled {
		t.Fatalf("status after disable = %s", "enabled")
	}
	if state := mode.State(); !state.RestartsAt.IsZero() {
		t.Fatalf("disable kept restarts_at = %v", state.RestartsAt)
	}

	for _, body := range []map[string]any{
		{},
		{"enabled": "yes"},
		{"enabled": true, "reason": "manual"},
	} {
		requireProblem(t, authRequest(t, router, http.MethodPut, adminPath, body, cookies["admin"]), http.StatusBadRequest)
	}
}
