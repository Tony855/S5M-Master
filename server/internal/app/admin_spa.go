package app

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// serveAdminSPA serves existing assets normally and falls back to index.html
// for browser document navigations handled by the client-side admin router.
// API requests and missing non-document assets must retain their real 404s.
func serveAdminSPA(static fs.FS) http.Handler {
	files := http.FileServer(http.FS(static))
	index, err := fs.ReadFile(static, "index.html")
	if err != nil {
		return files
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			files.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			files.ServeHTTP(w, r)
			return
		}

		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			files.ServeHTTP(w, r)
			return
		}
		if fs.ValidPath(name) {
			if _, statErr := fs.Stat(static, name); statErr == nil {
				files.ServeHTTP(w, r)
				return
			}
		}

		if path.Ext(name) != "" || !strings.Contains(r.Header.Get("Accept"), "text/html") {
			files.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader(string(index)))
	})
}
