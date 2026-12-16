package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/db"
	"pandalibrary/internal/db/migrations"
	"pandalibrary/internal/stats"
	"pandalibrary/internal/testutil"

	"github.com/go-chi/chi/v5"
)

func TestAuthHTTPFlowAndCookieAttributes(t *testing.T) {
	ctx := context.Background()
	databases := openHTTPTestDatabase(t)
	service, err := auth.NewService(ctx, databases.Writer, databases.Reader, true)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := chi.NewRouter()
	mount := AuthMount(service, logger)
	cookieProtection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	mount(router, cookieProtection)
	token := service.InitialSetupToken()
	setup := authRequest(t, router, http.MethodPost, "/api/v1/setup", map[string]string{
		"token": token, "username": "admin", "display_name": "Admin",
		"password": "correct horse battery", "locale": "en",
	}, nil)
	if setup.Code != http.StatusCreated {
		t.Fatalf("setup status = %d, body = %s", setup.Code, setup.Body.String())
	}
	cookies := setup.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("setup response cookies = %+v", cookies)
	}
	cookie := cookies[0]
	if cookie.Name != sessionCookieName || !cookie.HttpOnly || !cookie.Secure ||
		cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Fatalf("session cookie attributes = %+v", cookie)
	}

	me := authRequest(t, router, http.MethodGet, "/api/v1/auth/me", nil, cookie)
	if me.Code != http.StatusOK || strings.Contains(me.Body.String(), "password_hash") {
		t.Fatalf("authenticated me response = %d %s", me.Code, me.Body.String())
	}
	profile := authRequest(t, router, http.MethodPatch, "/api/v1/me/profile", map[string]string{
		"display_name": "New Name", "email": "reader@example.com", "locale": "zh",
	}, cookie)
	if profile.Code != http.StatusOK || !strings.Contains(profile.Body.String(), "New Name") ||
		!strings.Contains(profile.Body.String(), "reader@example.com") {
		t.Fatalf("profile update response = %d %s", profile.Code, profile.Body.String())
	}
	ownProfile := authRequest(t, router, http.MethodGet, "/api/v1/me/profile?id=1", nil, cookie)
	if ownProfile.Code != http.StatusOK || !strings.Contains(ownProfile.Body.String(), "reader@example.com") {
		t.Fatalf("own profile response = %d %s", ownProfile.Code, ownProfile.Body.String())
	}
	otherProfile := authRequest(t, router, http.MethodGet, "/api/v1/me/profile?id=2", nil, cookie)
	if otherProfile.Code != http.StatusForbidden {
		t.Fatalf("other profile response = %d %s", otherProfile.Code, otherProfile.Body.String())
	}
	invalidEmail := authRequest(t, router, http.MethodPatch, "/api/v1/me/profile", map[string]string{
		"email": "not-an-email",
	}, cookie)
	if invalidEmail.Code != http.StatusBadRequest {
		t.Fatalf("invalid email response = %d %s", invalidEmail.Code, invalidEmail.Body.String())
	}
	created := authRequest(t, router, http.MethodPost, "/api/v1/me/app-passwords", map[string]string{
		"kind": "opds", "label": "Device",
	}, cookie)
	if created.Code != http.StatusCreated || !strings.Contains(created.Body.String(), "secret") {
		t.Fatalf("app-password response = %d %s", created.Code, created.Body.String())
	}
	var response struct {
		AppPassword struct {
			ID int64 `json:"id"`
		} `json:"app_password"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	list := authRequest(t, router, http.MethodGet, "/api/v1/me/app-passwords", nil, cookie)
	if strings.Contains(list.Body.String(), "secret") || strings.Contains(list.Body.String(), "secret_hash") {
		t.Fatalf("app-password list exposed a secret: %s", list.Body.String())
	}
	revoke := authRequest(t, router, http.MethodDelete,
		"/api/v1/me/app-passwords/"+strconv.FormatInt(response.AppPassword.ID, 10), nil, cookie)
	if revoke.Code != http.StatusOK {
		t.Fatalf("revoke status = %d, body = %s", revoke.Code, revoke.Body.String())
	}
	logout := authRequest(t, router, http.MethodPost, "/api/v1/auth/logout", map[string]bool{}, cookie)
	if logout.Code != http.StatusOK {
		t.Fatalf("logout status = %d, body = %s", logout.Code, logout.Body.String())
	}
	unauthenticated := authRequest(t, router, http.MethodGet, "/api/v1/auth/me", nil, nil)
	if unauthenticated.Code != http.StatusUnauthorized ||
		!strings.Contains(unauthenticated.Header().Get("Content-Type"), "application/problem+json") {
		t.Fatalf("unauthenticated me response = %d %s", unauthenticated.Code, unauthenticated.Body.String())
	}
	login := authRequest(t, router, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "admin", "password": "correct horse battery",
	}, nil)
	if login.Code != http.StatusOK || len(login.Result().Cookies()) != 1 {
		t.Fatalf("login response = %d %s, cookies = %+v", login.Code, login.Body.String(), login.Result().Cookies())
	}
}

const (
	pendingViewerPassword    = "temporary password"
	pendingViewerNewPassword = "brand new password"
)

// pendingResetHTTPTest mounts the auth, admin-user, and stats routes and returns a
// session for the initial administrator created through first-run setup.
func pendingResetHTTPTest(t *testing.T) (http.Handler, *auth.Service, *http.Cookie) {
	t.Helper()
	ctx := context.Background()
	databases := openHTTPTestDatabase(t)
	service, err := auth.NewService(ctx, databases.Writer, databases.Reader, true)
	if err != nil {
		t.Fatal(err)
	}
	statistics, err := stats.NewService(databases.Reader)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := chi.NewRouter()
	cookieProtection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	AuthMount(service, logger)(router, cookieProtection)
	AdminUsersMount(service, logger)(router, cookieProtection)
	StatsMount(statistics, service, logger)(router, cookieProtection)
	setup := authRequest(t, router, http.MethodPost, "/api/v1/setup", map[string]string{
		"token": service.InitialSetupToken(), "username": "admin", "display_name": "Admin",
		"password": "correct horse battery", "locale": "en",
	}, nil)
	if setup.Code != http.StatusCreated {
		t.Fatalf("setup: %d %s", setup.Code, setup.Body)
	}
	cookies := setup.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("setup cookies: %+v", cookies)
	}
	return router, service, cookies[0]
}

func requirePasswordChangeProblem(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Code != http.StatusForbidden {
		t.Fatalf("gated request = %d %s", response.Code, response.Body)
	}
	if contentType := response.Header().Get("Content-Type"); !strings.Contains(contentType, "application/problem+json") {
		t.Fatalf("gated content type = %q", contentType)
	}
	var body struct {
		Status int    `json:"status"`
		Code   string `json:"code"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != http.StatusForbidden || body.Code != "password_change_required" {
		t.Fatalf("gated problem = %s", response.Body)
	}
}

func TestPrivateShelfUnlockHTTP(t *testing.T) {
	router, _, cookie := pendingResetHTTPTest(t)

	me := authRequest(t, router, http.MethodGet, "/api/v1/auth/me", nil, cookie)
	if me.Code != http.StatusOK || !strings.Contains(me.Body.String(), `"private_shelf_unlocked":false`) {
		t.Fatalf("initial me = %d %s", me.Code, me.Body)
	}
	wrong := authRequest(t, router, http.MethodPost, "/api/v1/me/private-shelf/unlock",
		map[string]string{"password": "wrong password"}, cookie)
	if wrong.Code != http.StatusBadRequest {
		t.Fatalf("wrong password unlock = %d %s", wrong.Code, wrong.Body)
	}
	unlocked := authRequest(t, router, http.MethodPost, "/api/v1/me/private-shelf/unlock",
		map[string]string{"password": "correct horse battery"}, cookie)
	if unlocked.Code != http.StatusOK || strings.TrimSpace(unlocked.Body.String()) != `{"unlocked":true}` {
		t.Fatalf("unlock = %d %s", unlocked.Code, unlocked.Body)
	}
	me = authRequest(t, router, http.MethodGet, "/api/v1/auth/me", nil, cookie)
	if me.Code != http.StatusOK || !strings.Contains(me.Body.String(), `"private_shelf_unlocked":true`) {
		t.Fatalf("unlocked me = %d %s", me.Code, me.Body)
	}
	locked := authRequest(t, router, http.MethodPost, "/api/v1/me/private-shelf/lock", nil, cookie)
	if locked.Code != http.StatusNoContent {
		t.Fatalf("lock = %d %s", locked.Code, locked.Body)
	}
	me = authRequest(t, router, http.MethodGet, "/api/v1/auth/me", nil, cookie)
	if me.Code != http.StatusOK || !strings.Contains(me.Body.String(), `"private_shelf_unlocked":false`) {
		t.Fatalf("locked me = %d %s", me.Code, me.Body)
	}

	// A successful unlock resets the rate limiter: four failures, a success, then
	// four more failures must not trip the five-attempt limit.
	for range 4 {
		response := authRequest(t, router, http.MethodPost, "/api/v1/me/private-shelf/unlock",
			map[string]string{"password": "wrong password"}, cookie)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("failed unlock = %d %s", response.Code, response.Body)
		}
	}
	if response := authRequest(t, router, http.MethodPost, "/api/v1/me/private-shelf/unlock",
		map[string]string{"password": "correct horse battery"}, cookie); response.Code != http.StatusOK {
		t.Fatalf("unlock after failures = %d %s", response.Code, response.Body)
	}
	for range 4 {
		response := authRequest(t, router, http.MethodPost, "/api/v1/me/private-shelf/unlock",
			map[string]string{"password": "wrong password"}, cookie)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("failed unlock after reset = %d %s", response.Code, response.Body)
		}
	}
	if response := authRequest(t, router, http.MethodPost, "/api/v1/me/private-shelf/unlock",
		map[string]string{"password": "correct horse battery"}, cookie); response.Code != http.StatusOK {
		t.Fatalf("second unlock after reset = %d %s", response.Code, response.Body)
	}
}

func TestPendingPasswordResetIsGated(t *testing.T) {
	router, _, adminCookie := pendingResetHTTPTest(t)
	created := authRequest(t, router, http.MethodPost, "/api/v1/admin/users", map[string]string{
		"username": "pending", "display_name": "Pending", "password": pendingViewerPassword,
		"role": "user", "locale": "en",
	}, adminCookie)
	if created.Code != http.StatusCreated {
		t.Fatalf("create pending user: %d %s", created.Code, created.Body)
	}
	var createdBody struct {
		User auth.AdminUser `json:"user"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &createdBody); err != nil {
		t.Fatal(err)
	}
	if !createdBody.User.MustChangePassword || createdBody.User.Disabled {
		t.Fatalf("admin-created user: %+v", createdBody.User)
	}

	login := authRequest(t, router, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "pending", "password": pendingViewerPassword,
	}, nil)
	if login.Code != http.StatusOK || len(login.Result().Cookies()) != 1 {
		t.Fatalf("pending login: %d %s, cookies = %+v", login.Code, login.Body, login.Result().Cookies())
	}
	cookie := login.Result().Cookies()[0]

	me := authRequest(t, router, http.MethodGet, "/api/v1/auth/me", nil, cookie)
	var meBody struct {
		User auth.User `json:"user"`
	}
	if me.Code != http.StatusOK {
		t.Fatalf("pending me: %d %s", me.Code, me.Body)
	}
	if err := json.Unmarshal(me.Body.Bytes(), &meBody); err != nil {
		t.Fatal(err)
	}
	if !meBody.User.MustChangePassword {
		t.Fatalf("pending me flag: %s", me.Body)
	}
	if profile := authRequest(t, router, http.MethodGet, "/api/v1/me/profile", nil, cookie); profile.Code != http.StatusOK {
		t.Fatalf("pending profile: %d %s", profile.Code, profile.Body)
	}

	// Both representative gated routes sit behind SessionMiddleware: a reading-statistics
	// route from a non-admin mount and an administrator account route.
	requirePasswordChangeProblem(t, authRequest(t, router, http.MethodGet,
		"/api/v1/stats/books?timezone=UTC", nil, cookie))
	requirePasswordChangeProblem(t, authRequest(t, router, http.MethodGet, "/api/v1/admin/users", nil, cookie))

	// The pending viewer is forbidden, never unauthenticated or disabled.
	detail := authRequest(t, router, http.MethodGet,
		fmt.Sprintf("/api/v1/admin/users/%d", createdBody.User.ID), nil, adminCookie)
	if detail.Code != http.StatusOK {
		t.Fatalf("admin read of pending user: %d %s", detail.Code, detail.Body)
	}
	var detailBody struct {
		User auth.AdminUser `json:"user"`
	}
	if err := json.Unmarshal(detail.Body.Bytes(), &detailBody); err != nil {
		t.Fatal(err)
	}
	if detailBody.User.Disabled || !detailBody.User.MustChangePassword {
		t.Fatalf("pending account state: %+v", detailBody.User)
	}
	if gated := authRequest(t, router, http.MethodGet, "/api/v1/admin/users", nil, cookie); gated.Code == http.StatusUnauthorized {
		t.Fatalf("pending viewer treated as unauthenticated: %d %s", gated.Code, gated.Body)
	}

	// Logout stays reachable while the reset is pending; it uses its own session.
	second := authRequest(t, router, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "pending", "password": pendingViewerPassword,
	}, nil)
	if second.Code != http.StatusOK || len(second.Result().Cookies()) != 1 {
		t.Fatalf("second pending login: %d %s", second.Code, second.Body)
	}
	logout := authRequest(t, router, http.MethodPost, "/api/v1/auth/logout", map[string]bool{}, second.Result().Cookies()[0])
	if logout.Code != http.StatusOK || strings.TrimSpace(logout.Body.String()) != `{"logged_out":true}` {
		t.Fatalf("pending logout: %d %s", logout.Code, logout.Body)
	}

	wrong := authRequest(t, router, http.MethodPost, "/api/v1/me/password", map[string]string{
		"current_password": "wrong current password", "new_password": pendingViewerNewPassword,
	}, cookie)
	if wrong.Code != http.StatusBadRequest || !strings.Contains(wrong.Body.String(), "current password") {
		t.Fatalf("wrong current password: %d %s", wrong.Code, wrong.Body)
	}
	requirePasswordChangeProblem(t, authRequest(t, router, http.MethodGet,
		"/api/v1/stats/books?timezone=UTC", nil, cookie))

	changed := authRequest(t, router, http.MethodPost, "/api/v1/me/password", map[string]string{
		"current_password": pendingViewerPassword, "new_password": pendingViewerNewPassword,
	}, cookie)
	if changed.Code != http.StatusOK || strings.TrimSpace(changed.Body.String()) != `{"changed":true}` {
		t.Fatalf("change password: %d %s", changed.Code, changed.Body)
	}
	statistics := authRequest(t, router, http.MethodGet,
		"/api/v1/stats/books?timezone=UTC", nil, cookie)
	if statistics.Code != http.StatusOK {
		t.Fatalf("stats after change: %d %s", statistics.Code, statistics.Body)
	}
	after := authRequest(t, router, http.MethodGet, "/api/v1/auth/me", nil, cookie)
	if after.Code != http.StatusOK {
		t.Fatalf("me after change: %d %s", after.Code, after.Body)
	}
	if err := json.Unmarshal(after.Body.Bytes(), &meBody); err != nil {
		t.Fatal(err)
	}
	if meBody.User.MustChangePassword {
		t.Fatalf("me after change still pending: %s", after.Body)
	}
}

// routeInventoryExclusions lists discovered routes that are deliberately outside the pending
// password-change gate, with the reason each one is exempt.
var routeInventoryExclusions = map[string]string{
	"GET /healthz":             "liveness probe, not an API route",
	"GET /api/v1/setup":        "first-run setup status, answered before any session exists",
	"POST /api/v1/setup":       "first-run setup, which creates the first session",
	"POST /api/v1/auth/login":  "creates the session",
	"POST /api/v1/auth/logout": "must stay reachable while a reset is pending",
	"GET /api/v1/version":      "public build provenance",
	"GET /api/v1/site":         "public site status",
	"GET /api/v1/book-cover":   "public cover defaults",
	"GET /api/v1/auth/me":      "pending-gate allowlist",
	"GET /api/v1/me/profile":   "pending-gate allowlist",
	"POST /api/v1/me/password": "pending-gate allowlist",
}

// TestPendingGateCoversEverySecuredRoute walks the production route table and proves that a
// pending viewer is stopped by SessionMiddleware on every route that is not explicitly exempt.
func TestPendingGateCoversEverySecuredRoute(t *testing.T) {
	ctx := context.Background()
	databases := openHTTPTestDatabase(t)
	service, err := auth.NewService(ctx, databases.Writer, databases.Reader, true)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	// Mirrors the mount list and order of internal/app. NewRouter's own shell (healthz, SPA
	// fallback) is built by the same production mount list below, so the shell routes are
	// exercised where they exist. The OPDS mount is absent because internal/opds returns a
	// Mount from this package and so cannot be imported by an in-package test; it
	// authenticates with HTTP Basic app passwords instead of the session cookie, so none of
	// its routes reach SessionMiddleware. Services are nil because every secured request
	// below is rejected by the gate before its handler runs.
	mounts := []Mount{
		BackupMount(nil, nil, service, logger),
		SiteMount(nil, service, logger),
		AuthMount(service, logger),
		AdminUsersMount(service, logger),
		BookCoverMount(nil, service, logger),
		CatalogMount(nil, service, logger),
		MetadataMount(nil, service, logger),
		ReadingMount(nil, service, logger),
		AnnotationAssetsMount(nil, service, logger),
		ExportMount(nil, service, logger),
		SearchMount(nil, service, logger),
		DictionaryMount(nil, nil, service, logger),
		WordbookMount(nil, nil, service, logger),
		WordsMount(nil, service, logger),
		TrashMount(nil, service, logger),
		ImportMount(nil, nil, service, logger),
		UploadsMount(nil, nil, nil, service, logger),
		MessagesMount(nil, nil, service, logger),
		ShelfMount(nil, service, logger),
		ReviewMount(nil, service, logger),
		DashboardMount(nil, service, logger),
		KOSyncMount(nil, service, logger),
		MaintenanceMount(nil, service, logger),
		StatsMount(nil, service, logger),
		VersionMount(logger),
		BooksLookupMount(databases.Reader, nil, service, logger),
	}
	handler, err := NewRouter(RouterOptions{
		Database:     databases.Reader,
		Ready:        func() bool { return true },
		Assets:       fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html>")}},
		Logger:       logger,
		MaxBodyBytes: 1 << 20,
		Mounts:       mounts,
	})
	if err != nil {
		t.Fatal(err)
	}
	router, ok := handler.(chi.Routes)
	if !ok {
		t.Fatal("the production router does not expose its chi route inventory")
	}
	setup := authRequest(t, handler, http.MethodPost, "/api/v1/setup", map[string]string{
		"token": service.InitialSetupToken(), "username": "admin", "display_name": "Admin",
		"password": "correct horse battery", "locale": "en",
	}, nil)
	if setup.Code != http.StatusCreated {
		t.Fatalf("setup: %d %s", setup.Code, setup.Body)
	}
	adminCookie := setup.Result().Cookies()[0]
	created := authRequest(t, handler, http.MethodPost, "/api/v1/admin/users", map[string]string{
		"username": "reader", "display_name": "Reader", "password": pendingViewerPassword,
		"role": "user", "locale": "en",
	}, adminCookie)
	if created.Code != http.StatusCreated {
		t.Fatalf("create pending reader: %d %s", created.Code, created.Body)
	}
	login := authRequest(t, handler, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "reader", "password": pendingViewerPassword,
	}, nil)
	if login.Code != http.StatusOK || len(login.Result().Cookies()) != 1 {
		t.Fatalf("pending login: %d %s", login.Code, login.Body)
	}
	cookie := login.Result().Cookies()[0]

	param := regexp.MustCompile(`\{[^/{}]+\}`)
	var secured, excluded []string
	if err := chi.Walk(router, func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		key := method + " " + pattern
		switch {
		case routeInventoryExclusions[key] != "":
			excluded = append(excluded, key)
		case strings.HasPrefix(pattern, "/kosync"):
			// The KOReader protocol authenticates with header credentials, not the session cookie.
			excluded = append(excluded, key)
		default:
			secured = append(secured, key)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	const minSecuredRoutes = 60
	if len(secured) < minSecuredRoutes {
		t.Fatalf("discovered %d secured routes, want at least %d: %v", len(secured), minSecuredRoutes, secured)
	}
	t.Logf("secured routes: %d, excluded routes: %d", len(secured), len(excluded))
	for _, route := range secured {
		method, pattern, _ := strings.Cut(route, " ")
		path := param.ReplaceAllString(pattern, "1")
		response := authRequest(t, handler, method, path, nil, cookie)
		if response.Code != http.StatusForbidden {
			t.Errorf("%s: %d %s, want the pending-password 403", route, response.Code, response.Body)
			continue
		}
		var body struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Errorf("%s: decode problem: %v", route, err)
			continue
		}
		if body.Code != "password_change_required" {
			t.Errorf("%s: problem code = %q, want password_change_required (%s)", route, body.Code, response.Body)
		}
	}
}

func TestAuthHTTPRejectsInvalidAndRateLimitedRequests(t *testing.T) {
	ctx := context.Background()
	databases := openHTTPTestDatabase(t)
	service, err := auth.NewService(ctx, databases.Writer, databases.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := chi.NewRouter()
	mount := AuthMount(service, logger)
	cookieProtection, err := CookieProtection(nil, logger)
	if err != nil {
		t.Fatal(err)
	}
	mount(router, cookieProtection)

	invalid := authRequest(t, router, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "missing", "password": "correct horse battery",
	}, nil)
	if invalid.Code != http.StatusUnauthorized {
		t.Fatalf("invalid login status = %d, body = %s", invalid.Code, invalid.Body.String())
	}
	for range 4 {
		_ = authRequest(t, router, http.MethodPost, "/api/v1/auth/login", map[string]string{
			"username": "missing", "password": "correct horse battery",
		}, nil)
	}
	limited := authRequest(t, router, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "missing", "password": "correct horse battery",
	}, nil)
	if limited.Code != http.StatusTooManyRequests || limited.Header().Get("Retry-After") == "" {
		t.Fatalf("rate-limited login = %d, headers = %v", limited.Code, limited.Header())
	}
	unknownField := authRequest(t, router, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "missing", "password": "correct horse battery", "admin": "true",
	}, nil)
	if unknownField.Code != http.StatusTooManyRequests {
		t.Fatalf("unknown-field request should still be throttled, status = %d", unknownField.Code)
	}
	setupRequired := authRequest(t, router, http.MethodGet, "/api/v1/setup", nil, nil)
	if setupRequired.Code != http.StatusOK || !strings.Contains(setupRequired.Body.String(), `"required":true`) {
		t.Fatalf("setup status response = %d %s", setupRequired.Code, setupRequired.Body.String())
	}
	for range 5 {
		response := authRequest(t, router, http.MethodPost, "/api/v1/setup", map[string]string{
			"token": "invalid", "username": "admin", "password": "correct horse battery",
		}, nil)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("invalid setup token status = %d, body = %s", response.Code, response.Body.String())
		}
	}
	setupLimited := authRequest(t, router, http.MethodPost, "/api/v1/setup", map[string]string{
		"token": "invalid", "username": "admin", "password": "correct horse battery",
	}, nil)
	if setupLimited.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited setup status = %d, body = %s", setupLimited.Code, setupLimited.Body.String())
	}
}

func TestRequireRoleUsesAuthenticatedViewer(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := RequireRole("admin", logger)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, test := range []struct {
		name string
		user *auth.User
		want int
	}{
		{name: "missing viewer", want: http.StatusUnauthorized},
		{name: "wrong role", user: &auth.User{ID: 2, Role: "user"}, want: http.StatusForbidden},
		{name: "administrator", user: &auth.User{ID: 1, Role: "admin"}, want: http.StatusNoContent},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/admin", nil)
			if test.user != nil {
				request = request.WithContext(context.WithValue(request.Context(), viewerContextKey{}, *test.user))
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.want {
				t.Fatalf("role response = %d, want %d", response.Code, test.want)
			}
		})
	}
}

func openHTTPTestDatabase(t *testing.T) *db.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pandalibrary.db")
	ctx := context.Background()
	databases, err := db.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := databases.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
	runner, err := migrations.NewRunner(databases.Writer, path, migrations.Files(), migrations.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if err := testutil.RelaxSinglePublicLibrary(ctx, databases.Writer); err != nil {
		t.Fatal(err)
	}
	return databases
}

func authRequest(t *testing.T, handler http.Handler, method, path string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var requestBody io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		requestBody = bytes.NewReader(encoded)
	}
	request := httptest.NewRequest(method, path, requestBody)
	request.RemoteAddr = "192.0.2.10:54321"
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
