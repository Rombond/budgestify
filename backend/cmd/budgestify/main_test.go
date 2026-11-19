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
	h := newRouter(api.Options{Auth: auth.New(st, auth.Options{OnUserCreate: ledger.SeedPersonalCategories}), Ledger: ledger.New(st, ledger.Options{})}, "")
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

func csp(t *testing.T, host string) string {
	t.Helper()
	h := securityHeaders(host)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	return rec.Header().Get("Content-Security-Policy")
}

func TestCSPAllowsPlaidLinkOnly(t *testing.T) {
	c := csp(t, "https://sandbox.plaid.com")
	for _, want := range []string{"https://cdn.plaid.com/link/v2/stable/link-initialize.js; style-src", "connect-src 'self' https://sandbox.plaid.com;", "frame-src 'self' https://cdn.plaid.com;", "frame-ancestors 'none'"} {
		if !strings.Contains(c, want) {
			t.Errorf("CSP lacks %q: %s", want, c)
		}
	}
	if strings.Contains(c, "production.plaid.com") || strings.Contains(c, "*.plaid.com") || strings.Contains(c, "script-src 'self' https://cdn.plaid.com;") {
		t.Errorf("CSP too wide: %s", c)
	}
	if c := csp(t, ""); !strings.Contains(c, "connect-src 'self';") {
		t.Errorf("no Plaid host expected: %s", c)
	}
}

// The development connector links with fake-N and starts with unmapped accounts.
func TestDevConnectorLinks(t *testing.T) {
	c := devConnector()
	item, err := c.Exchange(context.Background(), "fake-1")
	if err != nil {
		t.Fatal(err)
	}
	a, err := c.Accounts(context.Background(), item.AccessToken)
	if err != nil || len(a.List) != 3 {
		t.Fatalf("accounts: %v %v", a, err)
	}
}
