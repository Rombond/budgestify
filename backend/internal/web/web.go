// Package web serves the built SvelteKit SPA embedded in the binary. The Docker build copies frontend/build into
// dist/ before compiling; a binary built without it has an empty dist/ and answers 404 outside the API.
package web

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
)

//go:embed all:dist
var dist embed.FS

// Handler serves the SPA's files (GET and HEAD only, 405 otherwise). Any path that is not a file, directories
// included (no listings), gets index.html so client-side routes work.
func Handler() http.Handler {
	root, _ := fs.Sub(dist, "dist")
	return handler(root)
}

// assets are the files whose name holds a hash of their content: they never change.
const assets = "_app/immutable/"

func handler(root fs.FS) http.Handler {
	files := http.FileServerFS(root)
	etag := ""
	if raw, err := fs.ReadFile(root, "index.html"); err == nil {
		sum := sha256.Sum256(raw)
		etag = `"` + base64.RawURLEncoding.EncodeToString(sum[:12]) + `"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if info, err := fs.Stat(root, name); name == "" || err != nil || info.IsDir() {
			if strings.HasPrefix(name, assets) {
				// a chunk of another build: the shell in its place would be refused as a script, and say nothing
				http.NotFound(w, r)
				return
			}
			if _, err := fs.Stat(root, "index.html"); err != nil {
				http.NotFound(w, r)
				return
			}
			// "/" makes FileServer serve index.html (it redirects a literal /index.html to /)
			r = r.Clone(r.Context())
			r.URL.Path = "/"
			// the shell names the build's files: always asked again, answered 304 while the build is the same
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("ETag", etag)
		} else if strings.HasPrefix(name, assets) {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		// the service worker must always be revalidated so a new release takes over
		if name == "service-worker.js" {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}

var inlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// ScriptHashes are the CSP sources ('sha256-…') of the inline scripts of the embedded index.html (SvelteKit's
// start-up script), so the CSP allows them without 'unsafe-inline'. Empty when no SPA is built in.
var ScriptHashes = sync.OnceValue(func() []string {
	raw, err := dist.ReadFile("dist/index.html")
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range inlineScript.FindAllSubmatch(raw, -1) {
		sum := sha256.Sum256(m[1])
		out = append(out, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	return out
})
