package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/auth"
	"github.com/Rombond/budgestify/backend/internal/store"
)

func serve(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	st, err := store.Open(context.Background(), "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	rec := httptest.NewRecorder()
	NewHandler(Options{Auth: auth.New(st, auth.Options{})}).ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestHealth(t *testing.T) {
	rec := serve(t, http.MethodGet, "/api/v1/health")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}
	var got Health
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Status != HealthStatusOk || got.Version != Version {
		t.Fatalf("body = %+v, want status ok and version %q", got, Version)
	}
}

func TestUnknownRouteAndMethodAreJSONErrors(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		status       int
		code         string
	}{
		{http.MethodGet, "/api/v1/nope", http.StatusNotFound, "not_found"},
		{http.MethodGet, "/api/health", http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/v1/health", http.StatusMethodNotAllowed, "method_not_allowed"},
	} {
		rec := serve(t, tc.method, tc.path)
		var got Error
		if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
			t.Fatalf("%s %s: body is not JSON: %v", tc.method, tc.path, err)
		}
		if rec.Code != tc.status || got.Code != tc.code {
			t.Errorf("%s %s = %d %q, want %d %q", tc.method, tc.path, rec.Code, got.Code, tc.status, tc.code)
		}
	}
}
