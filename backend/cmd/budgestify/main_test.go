package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/api"
	"github.com/Rombond/budgestify/backend/internal/auth"
	"github.com/Rombond/budgestify/backend/internal/ledger"
	"github.com/Rombond/budgestify/backend/internal/store"
)

// /api/* never falls through to the SPA: unknown routes and wrong methods are JSON errors.
func TestAPIRoutesNeverServeTheSPA(t *testing.T) {
	st, err := store.Open(context.Background(), "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	h := newRouter(api.Options{Auth: auth.New(st, auth.Options{OnUserCreate: ledger.SeedPersonalCategories}), Ledger: ledger.New(st, ledger.Options{})})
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
