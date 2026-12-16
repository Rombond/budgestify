package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandler(t *testing.T) {
	h := handler(fstest.MapFS{
		"index.html":          {Data: []byte("<title>shell</title>")},
		"_app/immutable/a.js": {Data: []byte("js")},
	})
	for _, tc := range []struct {
		method, path string
		status       int
		body         string
	}{
		{http.MethodGet, "/", 200, "shell"},
		{http.MethodGet, "/some/client/route", 200, "shell"},
		{http.MethodGet, "/_app/", 200, "shell"}, // a directory: the shell, never a listing
		{http.MethodGet, "/_app/immutable/a.js", 200, "js"},
		{http.MethodPost, "/", 405, ""},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.body) {
			t.Errorf("%s %s = %d %q, want %d containing %q", tc.method, tc.path, rec.Code, rec.Body.String(), tc.status, tc.body)
		}
	}
}

func TestCaching(t *testing.T) {
	h := handler(fstest.MapFS{"index.html": {Data: []byte("shell")}, "_app/immutable/a.js": {Data: []byte("js")}})
	get := func(path string, header ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if len(header) == 2 {
			r.Header.Set(header[0], header[1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := get("/_app/immutable/a.js"); w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("asset: %d %v", w.Code, w.Header())
	}
	if w := get("/_app/immutable/gone.js"); w.Code != 404 || strings.Contains(w.Body.String(), "shell") {
		t.Errorf("a missing asset: %d %s", w.Code, w.Body)
	}
	w := get("/transactions")
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-cache" || w.Header().Get("ETag") == "" {
		t.Fatalf("shell: %d %v", w.Code, w.Header())
	}
	if again := get("/transactions", "If-None-Match", w.Header().Get("ETag")); again.Code != http.StatusNotModified {
		t.Errorf("the same shell again: %d", again.Code)
	}
}
