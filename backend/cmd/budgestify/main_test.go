package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// /api/* never falls through to the SPA: unknown routes and wrong methods are JSON errors.
func TestAPIRoutesNeverServeTheSPA(t *testing.T) {
	h := newRouter()
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/api/v1/health", 200},
		{http.MethodGet, "/api/unknown", 404},
		{http.MethodGet, "/api", 404},
		{http.MethodDelete, "/api/v1/health", 405},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.status || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
			t.Errorf("%s %s = %d %q, want %d JSON", tc.method, tc.path, rec.Code, rec.Header().Get("Content-Type"), tc.status)
		}
	}
}
