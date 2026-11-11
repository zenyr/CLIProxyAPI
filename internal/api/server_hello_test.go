package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClaudeConnectionWarmup(t *testing.T) {
	server := newTestServer(t)

	for _, target := range []string{"/api/hello", "/api/hello?client=claude"} {
		t.Run(target, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodHead, target, nil)
			request.Header.Set("User-Agent", "Bun/1.4.4")
			response := httptest.NewRecorder()
			server.engine.ServeHTTP(response, request)

			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
			}
			if response.Body.Len() != 0 {
				t.Fatalf("HEAD body length = %d, want 0", response.Body.Len())
			}
		})
	}
}
