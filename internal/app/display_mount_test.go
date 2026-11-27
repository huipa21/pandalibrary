package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDisplayDefaultsAreMountedPublicly(t *testing.T) {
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
	application.handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/display", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"time_zone":"auto"`) ||
		!strings.Contains(response.Body.String(), `"date_format":{"kind":"preset","id":"medium"}`) {
		t.Fatalf("public display defaults = %d %s", response.Code, response.Body)
	}

	write := httptest.NewRecorder()
	application.handler.ServeHTTP(write, httptest.NewRequest(http.MethodPut, "/api/v1/admin/display", strings.NewReader(`{}`)))
	if write.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous display write = %d %s", write.Code, write.Body)
	}
}
