package app

import (
	"crypto/sha256"
	"fmt"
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
	assetETags := make(map[string]string)
	_ = fs.WalkDir(static, ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return nil
		}
		data, readErr := fs.ReadFile(static, name)
		if readErr == nil {
			digest := sha256.Sum256(data)
			assetETags[name] = fmt.Sprintf("\"%x\"", digest[:])
		}
		return nil
	})
	serveAsset := func(w http.ResponseWriter, r *http.Request, name string) {
		if etag := assetETags[name]; etag != "" {
			w.Header().Set("ETag", etag)
			if matchesIfNoneMatch(r.Header.Values("If-None-Match"), etag) {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		files.ServeHTTP(w, r)
	}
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
			serveAsset(w, r, "index.html")
			return
		}
		if fs.ValidPath(name) {
			if info, statErr := fs.Stat(static, name); statErr == nil && info.Mode().IsRegular() {
				serveAsset(w, r, name)
				return
			}
		}

		if path.Ext(name) != "" || !strings.Contains(r.Header.Get("Accept"), "text/html") {
			files.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		if etag := assetETags["index.html"]; etag != "" {
			w.Header().Set("ETag", etag)
			if matchesIfNoneMatch(r.Header.Values("If-None-Match"), etag) {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader(string(index)))
	})
}

// matchesIfNoneMatch applies the weak comparison required for GET/HEAD
// conditional requests. It also accepts the wildcard validator.
func matchesIfNoneMatch(values []string, current string) bool {
	for _, value := range values {
		for _, candidate := range strings.Split(value, ",") {
			candidate = strings.TrimSpace(candidate)
			if candidate == "*" || candidate == current || strings.TrimPrefix(candidate, "W/") == current {
				return true
			}
		}
	}
	return false
}
