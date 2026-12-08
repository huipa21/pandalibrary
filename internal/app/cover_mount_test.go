package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBookCoverDefaultsAreMountedPublicly(t *testing.T) {
	application, err := newApplication(context.Background(), testConfig(t), testLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := application.close(); err != nil {
			t.Error(err)
		}
	})

	response := httptest.NewRecorder()
	application.handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/book-cover", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"phone":{"size":120,"spacing":8}`) {
		t.Fatalf("public book cover defaults = %d %s", response.Code, response.Body)
	}

	write := httptest.NewRecorder()
	application.handler.ServeHTTP(write, httptest.NewRequest(http.MethodPut, "/api/v1/admin/book-cover", strings.NewReader(`{}`)))
	if write.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous book cover write = %d %s", write.Code, write.Body)
	}
}
