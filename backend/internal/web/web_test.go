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
