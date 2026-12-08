package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/db"

	"github.com/go-chi/chi/v5"
)

func adminHTTPTest(t *testing.T) (http.Handler, *auth.Service, *db.DB, *http.Cookie, *http.Cookie) {
	t.Helper()
	databases := openHTTPTestDatabase(t)
	service, err := auth.NewService(t.Context(), databases.Writer, databases.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	var cookies []*http.Cookie
	// The initial administrator comes from first-run setup, so it has no pending password reset.
	if _, err := service.CreateInitialAdmin(t.Context(), service.InitialSetupToken(), auth.CreateUserInput{
		Username: "admin", Password: "correct horse battery",
	}); err != nil {
		t.Fatal(err)
	}
	reader, err := service.CreateUser(t.Context(), auth.CreateUserInput{
		Username: "user", Role: "user", Password: "temporary password",
	})
	if err != nil {
		t.Fatal(err)
	}
	// CreateUser marks the account as pending a forced reset, so the flag must be cleared
	// through the real self-service path here. A pending reader would be rejected by the
	// session gate, and the authorization assertions below would keep passing with
	// RequireRole removed.
	if err := service.ChangePassword(t.Context(), reader.ID, "temporary password", "reader chosen password"); err != nil {
		t.Fatal(err)
	}
	for _, account := range []struct{ username, password string }{
		{"admin", "correct horse battery"},
		{"user", "reader chosen password"},
	} {
		session, err := service.Login(t.Context(), account.username, account.password, "", "")
		if err != nil {
			t.Fatal(err)
		}
		cookies = append(cookies, &http.Cookie{Name: sessionCookieName, Value: session.Token})
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := chi.NewRouter()
	protection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	AdminUsersMount(service, logger)(router, protection)
	return router, service, databases, cookies[0], cookies[1]
}

func TestAdminUsersHTTPAuthorizationAndOrigin(t *testing.T) {
	router, service, _, admin, reader := adminHTTPTest(t)
	app, err := service.CreateAppPassword(t.Context(), 1, "opds", "Device")
	if err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []struct {
		method, path, body string
	}{
		{"GET", "/api/v1/admin/users", ""},
		{"GET", "/api/v1/admin/users/2", ""},
		{"POST", "/api/v1/admin/users", `{"username":"new","password":"correct horse battery"}`},
		{"PATCH", "/api/v1/admin/users/2", `{"display_name":"Changed"}`},
		{"DELETE", "/api/v1/admin/users/2", ""},
		{"POST", "/api/v1/admin/users/2/reset-password", `{"password":"replacement password"}`},
		{"POST", "/api/v1/admin/users/2/revoke-credentials", `{}`},
	} {
		t.Run(endpoint.method+" "+endpoint.path, func(t *testing.T) {
			for _, actor := range []struct {
				cookie *http.Cookie
				want   int
			}{{nil, 401}, {reader, 403}, {&http.Cookie{Name: sessionCookieName, Value: "invalid"}, 401}} {
				request := httptest.NewRequest(endpoint.method, endpoint.path, strings.NewReader(endpoint.body))
				if actor.cookie != nil {
					request.AddCookie(actor.cookie)
				}
				response := httptest.NewRecorder()
				router.ServeHTTP(response, request)
				if response.Code != actor.want || !strings.Contains(response.Header().Get("Content-Type"), "application/problem+json") {
					t.Fatalf("authorization = %d %s, want %d", response.Code, response.Body, actor.want)
				}
				if actor.want == http.StatusForbidden {
					// A genuine role denial, not the pending-password-change gate.
					var body map[string]any
					if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
						t.Fatal(err)
					}
					if code, present := body["code"]; present {
						t.Fatalf("role denial carried a problem code: %v", code)
					}
				}
			}
			basic := httptest.NewRequest(endpoint.method, endpoint.path, strings.NewReader(endpoint.body))
			basic.SetBasicAuth("admin", app.Secret)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, basic)
			if response.Code != 401 {
				t.Fatalf("app password accepted as browser auth: %d", response.Code)
			}
			if endpoint.method != "GET" {
				for _, header := range []string{"Origin", "Sec-Fetch-Site"} {
					request := httptest.NewRequest(endpoint.method, endpoint.path, strings.NewReader(endpoint.body))
					request.AddCookie(admin)
					value := "https://evil.example"
					if header == "Sec-Fetch-Site" {
						value = "cross-site"
					}
					request.Header.Set(header, value)
					response := httptest.NewRecorder()
					router.ServeHTTP(response, request)
					if response.Code != 403 {
						t.Fatalf("cross-origin %s: %d %s", header, response.Code, response.Body)
					}
				}
			}
		})
	}
	// RequireRole must reject the reader before the handler validates anything: an invalid
	// limit would otherwise come back as a 400 validation problem instead of a 403.
	readerDenied := authRequest(t, router, http.MethodGet, "/api/v1/admin/users?limit=999", nil, reader)
	if readerDenied.Code != http.StatusForbidden {
		t.Fatalf("reader reached the account handler: %d %s", readerDenied.Code, readerDenied.Body)
	}
	var deniedBody map[string]any
	if err := json.Unmarshal(readerDenied.Body.Bytes(), &deniedBody); err != nil {
		t.Fatal(err)
	}
	if code, present := deniedBody["code"]; present {
		t.Fatalf("role denial carried a problem code: %v", code)
	}
}

func TestAdminUsersHTTPCRUDAndSafeDTO(t *testing.T) {
	router, _, _, admin, _ := adminHTTPTest(t)
	created := authRequest(t, router, "POST", "/api/v1/admin/users", map[string]string{
		"username": "reader", "display_name": "Reader", "password": "correct horse battery",
		"role": "user", "locale": "zh",
	}, admin)
	if created.Code != 201 {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	var result struct {
		User auth.AdminUser `json:"user"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/v1/admin/users/%d", result.User.ID)
	if result.User.ID < 1 || result.User.Disabled || result.User.Locale != "zh" || !result.User.MustChangePassword {
		t.Fatalf("created: %+v", result.User)
	}
	detail := authRequest(t, router, "GET", path, nil, admin)
	if detail.Code != 200 {
		t.Fatalf("get: %d %s", detail.Code, detail.Body)
	}
	var detailBody struct {
		User map[string]any `json:"user"`
	}
	if err := json.Unmarshal(detail.Body.Bytes(), &detailBody); err != nil {
		t.Fatal(err)
	}
	requireAdminUserDTOKeys(t, detailBody.User, true)
	if detailBody.User["must_change_password"] != true {
		t.Fatalf("admin-created user must change password: %s", detail.Body)
	}
	listBody := authRequest(t, router, "GET", "/api/v1/admin/users?limit=1", nil, admin)
	if listBody.Code != 200 {
		t.Fatalf("list: %d %s", listBody.Code, listBody.Body)
	}
	var list struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(listBody.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("list items: %s", listBody.Body)
	}
	requireAdminUserDTOKeys(t, list.Items[0], false)
	var page auth.AdminUsersPage
	first := authRequest(t, router, "GET", "/api/v1/admin/users?limit=1", nil, admin)
	if err := json.Unmarshal(first.Body.Bytes(), &page); err != nil || len(page.Items) != 1 || page.NextCursor == nil {
		t.Fatalf("first page: %s, %v", first.Body, err)
	}
	second := authRequest(t, router, "GET", "/api/v1/admin/users?limit=1&cursor="+url.QueryEscape(*page.NextCursor), nil, admin)
	var next auth.AdminUsersPage
	if err := json.Unmarshal(second.Body.Bytes(), &next); err != nil || len(next.Items) != 1 || next.Items[0].ID == page.Items[0].ID {
		t.Fatalf("second page: %s, %v", second.Body, err)
	}
	patched := authRequest(t, router, "PATCH", path, map[string]string{"display_name": ""}, admin)
	if patched.Code != 200 {
		t.Fatalf("patch: %d %s", patched.Code, patched.Body)
	}
	if err := json.Unmarshal(patched.Body.Bytes(), &result); err != nil ||
		result.User.DisplayName != "" || result.User.Username != "reader" || result.User.Locale != "zh" {
		t.Fatalf("patch omitted/empty fields: %s, %v", patched.Body, err)
	}
	duplicate := authRequest(t, router, "PATCH", path, map[string]string{"username": "ADMIN"}, admin)
	if duplicate.Code != 409 {
		t.Fatalf("duplicate username: %d %s", duplicate.Code, duplicate.Body)
	}
	revoke := authRequest(t, router, "POST", path+"/revoke-credentials", map[string]bool{}, admin)
	if revoke.Code != 200 || strings.TrimSpace(revoke.Body.String()) != `{"revoked":true}` {
		t.Fatalf("revoke: %d %s", revoke.Code, revoke.Body)
	}
	reset := authRequest(t, router, "POST", path+"/reset-password", map[string]string{"password": "replacement password"}, admin)
	if reset.Code != 200 || strings.TrimSpace(reset.Body.String()) != `{"reset":true}` {
		t.Fatalf("reset: %d %s", reset.Code, reset.Body)
	}
	deleted := authRequest(t, router, "DELETE", path, nil, admin)
	if deleted.Code != 200 || strings.TrimSpace(deleted.Body.String()) != `{"deleted":true}` {
		t.Fatalf("delete: %d %s", deleted.Code, deleted.Body)
	}
	for _, endpoint := range []struct {
		method, path string
		body         any
	}{
		{"GET", path, nil}, {"DELETE", path, nil}, {"PATCH", path, map[string]bool{}},
		{"POST", path + "/reset-password", map[string]string{"password": "replacement password"}},
		{"POST", path + "/revoke-credentials", map[string]bool{}},
	} {
		missing := authRequest(t, router, endpoint.method, endpoint.path, endpoint.body, admin)
		if missing.Code != 404 {
			t.Fatalf("missing user: %s %s: %d %s", endpoint.method, endpoint.path, missing.Code, missing.Body)
		}
	}
}

// adminUserDTOKeys is the complete, secret-free AdminUser key set; any other key leaks account internals.
var adminUserDTOKeys = map[string]bool{
	"id": true, "username": true, "display_name": true, "email": true, "role": true,
	"locale": true, "disabled": true, "must_change_password": true,
	"created_at": true, "updated_at": true,
}

// adminUserDetailKeys is the additional set allowed on the single-account detail response.
var adminUserDetailKeys = map[string]bool{
	"owned_libraries": true, "has_private_books": true,
}

func requireAdminUserDTOKeys(t *testing.T, user map[string]any, detail bool) {
	t.Helper()
	if len(user) == 0 {
		t.Fatal("account response carried no user object")
	}
	for key := range adminUserDTOKeys {
		if _, present := user[key]; !present {
			t.Fatalf("account DTO is missing key %q: %v", key, user)
		}
	}
	for key, value := range user {
		if !adminUserDTOKeys[key] && !(detail && adminUserDetailKeys[key]) {
			t.Fatalf("unsafe account key %q: %v", key, user)
		}
		if text, ok := value.(string); ok && (strings.HasPrefix(text, "$2a$") || strings.HasPrefix(text, "$2b$") ||
			strings.HasPrefix(text, "$2y$") || isHexDigest(text)) {
			t.Fatalf("unsafe account value for %q: %v", key, user)
		}
	}
}

// isHexDigest reports whether value looks like a 32- or 64-character lowercase hex hash.
func isHexDigest(value string) bool {
	if len(value) != 32 && len(value) != 64 {
		return false
	}
	for _, char := range value {
		if !strings.ContainsRune("0123456789abcdef", char) {
			return false
		}
	}
	return true
}

func TestAdminUsersHTTPStrictInputs(t *testing.T) {
	router, _, _, admin, _ := adminHTTPTest(t)
	for _, test := range []struct {
		method, path, body string
		want               int
	}{
		{"POST", "/api/v1/admin/users", `{"username":"ADMIN","password":"correct horse battery"}`, 409},
		{"POST", "/api/v1/admin/users", `{"username":"new","password":"short"}`, 400},
		{"POST", "/api/v1/admin/users", `{"username":"\u0000","password":"correct horse battery"}`, 400},
		{"POST", "/api/v1/admin/users", `{"username":"new","password":"correct horse battery","disabled":true}`, 400},
		{"POST", "/api/v1/admin/users", `{"username":"new","password":"correct horse battery","locale":"fr"}`, 400},
		{"POST", "/api/v1/admin/users", `{"username":"` + strings.Repeat("x", 65) + `","password":"correct horse battery"}`, 400},
		{"POST", "/api/v1/admin/users", `{"username":"new","password":"` + strings.Repeat("x", 1025) + `"}`, 400},
		{"POST", "/api/v1/admin/users", `{"username":"new","password":"correct horse battery","display_name":"` + strings.Repeat("x", 129) + `"}`, 400},
		{"POST", "/api/v1/admin/users", `{"username":"new","password":"correct horse battery","display_name":"` + strings.Repeat("x", 16384) + `"}`, 400},
		{"POST", "/api/v1/admin/users", "null", 400},
		{"POST", "/api/v1/admin/users", "[]", 400},
		{"POST", "/api/v1/admin/users", `{} {}`, 400},
		{"PATCH", "/api/v1/admin/users/2", `{"password":"replacement password"}`, 400},
		{"PATCH", "/api/v1/admin/users/2", `{"username":null}`, 400},
		{"PATCH", "/api/v1/admin/users/2", `{"disabled":null}`, 400},
		{"PATCH", "/api/v1/admin/users/2", `{"disabled":"true"}`, 400},
		{"PATCH", "/api/v1/admin/users/2", `{"display_name":"` + string([]byte{0xff}) + `"}`, 400},
		{"PATCH", "/api/v1/admin/users/1", `{"disabled":true}`, 409},
		{"PATCH", "/api/v1/admin/users/1", `{"role":"user"}`, 409},
		{"DELETE", "/api/v1/admin/users/1", "", 409},
		{"GET", "/api/v1/admin/users/0", "", 400},
		{"DELETE", "/api/v1/admin/users/-1", "", 400},
		{"GET", "/api/v1/admin/users/9223372036854775808", "", 400},
		{"GET", "/api/v1/admin/users/abc", "", 400},
		{"GET", "/api/v1/admin/users?limit=0", "", 400},
		{"GET", "/api/v1/admin/users?limit=101", "", 400},
		{"GET", "/api/v1/admin/users?limit=", "", 400},
		{"GET", "/api/v1/admin/users?limit=1&limit=2", "", 400},
		{"GET", "/api/v1/admin/users?role=admin", "", 400},
		{"GET", "/api/v1/admin/users?cursor=invalid", "", 400},
		{"POST", "/api/v1/admin/users/2/reset-password", `{"password":"short"}`, 400},
		{"POST", "/api/v1/admin/users/2/reset-password", `{"password":"replacement password","token":"hidden"}`, 400},
		{"POST", "/api/v1/admin/users/2/revoke-credentials", `{"sessions":true}`, 400},
		{"POST", "/api/v1/admin/users/2/revoke-credentials", `null`, 400},
		{"POST", "/api/v1/admin/users/2/revoke-credentials", ``, 400},
	} {
		request := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
		request.AddCookie(admin)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != test.want || !strings.Contains(response.Header().Get("Content-Type"), "application/problem+json") {
			t.Errorf("%s %s body %.80s: %d %s, want %d", test.method, test.path, test.body, response.Code, response.Body, test.want)
		}
	}
}

func TestAdminUsersHTTPSelfCredentialsInvalidateCookie(t *testing.T) {
	for _, operation := range []string{"reset-password", "revoke-credentials"} {
		t.Run(operation, func(t *testing.T) {
			router, _, _, admin, _ := adminHTTPTest(t)
			body := map[string]string{}
			if operation == "reset-password" {
				body["password"] = "replacement password"
			}
			response := authRequest(t, router, "POST", "/api/v1/admin/users/1/"+operation, body, admin)
			cookies := response.Result().Cookies()
			if response.Code != 200 || len(cookies) != 1 || cookies[0].MaxAge != -1 {
				t.Fatalf("self credentials: %d %s, cookies %+v", response.Code, response.Body, cookies)
			}
			next := authRequest(t, router, "GET", "/api/v1/admin/users", nil, admin)
			if next.Code != 401 {
				t.Fatalf("self session survived: %d %s", next.Code, next.Body)
			}
		})
	}
}

func TestAdminUsersHTTPDeleteWarningAndConfirm(t *testing.T) {
	router, _, databases, admin, _ := adminHTTPTest(t)
	created := authRequest(t, router, "POST", "/api/v1/admin/users", map[string]string{
		"username": "owner", "password": "correct horse battery", "role": "user",
	}, admin)
	if created.Code != 201 {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	var result struct {
		User auth.AdminUser `json:"user"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	var personalID int64
	if err := databases.Reader.QueryRow(`
		SELECT id FROM libraries WHERE kind = 'personal' AND personal_owner_id = ?`, result.User.ID).Scan(&personalID); err != nil {
		t.Fatalf("personal library: %v", err)
	}
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{query: `INSERT INTO libraries (id, name, slug, created_at, updated_at) VALUES (100, 'Owned', 'owned', 1, 1)`},
		{query: `INSERT INTO library_access (library_id, user_id, granted_at, role) VALUES (100, ?, 1, 'owner')`, args: []any{result.User.ID}},
		{query: `INSERT INTO books (id, library_id, title, sort_title, owner_id, visibility, created_at, updated_at)
			VALUES (900, ?, 'Secret', 'secret', ?, 'private', 1, 1)`, args: []any{personalID, result.User.ID}},
	} {
		if _, err := databases.Writer.Exec(statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	path := fmt.Sprintf("/api/v1/admin/users/%d", result.User.ID)
	detail := authRequest(t, router, "GET", path, nil, admin)
	if detail.Code != 200 {
		t.Fatalf("detail: %d %s", detail.Code, detail.Body)
	}
	var detailBody struct {
		User struct {
			OwnedLibraries []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"owned_libraries"`
			HasPrivateBooks bool `json:"has_private_books"`
		} `json:"user"`
	}
	if err := json.Unmarshal(detail.Body.Bytes(), &detailBody); err != nil {
		t.Fatal(err)
	}
	if !detailBody.User.HasPrivateBooks || len(detailBody.User.OwnedLibraries) != 1 ||
		detailBody.User.OwnedLibraries[0].ID != 100 || detailBody.User.OwnedLibraries[0].Name != "Owned" {
		t.Fatalf("warning detail = %s", detail.Body)
	}
	if strings.Contains(detail.Body.String(), "Secret") || strings.Contains(detail.Body.String(), `"book`) {
		t.Fatalf("warning detail leaked private books: %s", detail.Body)
	}
	denied := authRequest(t, router, "DELETE", path, nil, admin)
	if denied.Code != 409 || !strings.Contains(denied.Header().Get("Content-Type"), "application/problem+json") {
		t.Fatalf("unconfirmed delete: %d %s", denied.Code, denied.Body)
	}
	var problem map[string]any
	if err := json.Unmarshal(denied.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if problem["code"] != "user_deletion_requires_confirmation" || problem["has_private_books"] != true {
		t.Fatalf("conflict payload = %s", denied.Body)
	}
	if libraries, ok := problem["owned_libraries"].([]any); !ok || len(libraries) != 1 {
		t.Fatalf("conflict owned_libraries = %v", problem["owned_libraries"])
	}
	for _, bad := range []string{"?confirm=0", "?confirm=yes", "?confirm=1&confirm=1", "?other=1"} {
		response := authRequest(t, router, "DELETE", path+bad, nil, admin)
		if response.Code != 400 {
			t.Fatalf("invalid confirm %s = %d %s", bad, response.Code, response.Body)
		}
	}
	confirmed := authRequest(t, router, "DELETE", path+"?confirm=1", nil, admin)
	if confirmed.Code != 200 {
		t.Fatalf("confirmed delete: %d %s", confirmed.Code, confirmed.Body)
	}
	for _, query := range []string{
		"SELECT count(*) FROM libraries WHERE id = ?",
		"SELECT count(*) FROM books WHERE id = 900",
	} {
		var count int
		if err := databases.Reader.QueryRow(query, personalID).Scan(&count); err != nil || count != 0 {
			t.Fatalf("personal data survived: %s: %d, %v", query, count, err)
		}
	}
	var ownerRows int
	if err := databases.Reader.QueryRow(`SELECT count(*) FROM library_access WHERE library_id = 100`).Scan(&ownerRows); err != nil || ownerRows != 0 {
		t.Fatalf("public library owner rows = %d, %v", ownerRows, err)
	}
}
