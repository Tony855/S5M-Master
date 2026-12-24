package app

import (
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strconv"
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
		addVaryHeader(w.Header(), "Accept-Encoding")
		if etag := assetETags[name]; etag != "" {
			w.Header().Set("ETag", etag)
			if matchesIfNoneMatch(r.Header.Values("If-None-Match"), etag) {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		serveAdminAsset(w, r, files.ServeHTTP)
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
		addVaryHeader(w.Header(), "Accept-Encoding")
		if etag := assetETags["index.html"]; etag != "" {
			w.Header().Set("ETag", etag)
			if matchesIfNoneMatch(r.Header.Values("If-None-Match"), etag) {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		serveAdminAsset(w, r, func(w http.ResponseWriter, r *http.Request) {
			http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader(string(index)))
		})
	})
}


type adminGzipResponseWriter struct {
	http.ResponseWriter
	writer      *gzip.Writer
	wroteHeader bool
	compressed  bool
}

func (w *adminGzipResponseWriter) WriteHeader(statusCode int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	if statusCode < http.StatusOK || statusCode == http.StatusNoContent || statusCode == http.StatusNotModified ||
		!isCompressibleAdminContentType(w.Header().Get("Content-Type")) {
		w.ResponseWriter.WriteHeader(statusCode)
		return
	}
	w.Header().Del("Content-Length")
	w.Header().Set("Content-Encoding", "gzip")
	// Content-Encoding changes the representation bytes. A weak validator
	// keeps the identity and gzip variants semantically equivalent without
	// incorrectly claiming byte-for-byte identity.
	if etag := w.Header().Get("ETag"); etag != "" && !strings.HasPrefix(etag, "W/") {
		w.Header().Set("ETag", "W/"+etag)
	}
	w.compressed = true
	w.ResponseWriter.WriteHeader(statusCode)
}

func (w *adminGzipResponseWriter) Write(data []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if !w.compressed {
		return w.ResponseWriter.Write(data)
	}
	return w.writer.Write(data)
}

func (w *adminGzipResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func serveAdminAsset(w http.ResponseWriter, r *http.Request, serve func(http.ResponseWriter, *http.Request)) {
	addVaryHeader(w.Header(), "Accept-Encoding")
	if r.Method != http.MethodGet || r.Header.Get("Range") != "" ||
		!acceptsAdminGzip(r.Header.Get("Accept-Encoding")) || w.Header().Get("Content-Encoding") != "" {
		serve(w, r)
		return
	}
	writer, err := gzip.NewWriterLevel(w, gzip.BestSpeed)
	if err != nil {
		serve(w, r)
		return
	}
	wrapped := &adminGzipResponseWriter{ResponseWriter: w, writer: writer}
	serve(wrapped, r)
	if wrapped.compressed {
		_ = writer.Close()
	}
}

func acceptsAdminGzip(header string) bool {
	for _, item := range strings.Split(header, ",") {
		parts := strings.Split(item, ";")
		if !strings.EqualFold(strings.TrimSpace(parts[0]), "gzip") {
			continue
		}
		for _, parameter := range parts[1:] {
			name, value, ok := strings.Cut(strings.TrimSpace(parameter), "=")
			if ok && strings.EqualFold(name, "q") {
				quality, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
				return err == nil && quality > 0 && quality <= 1
			}
		}
		return true
	}
	return false
}

func isCompressibleAdminContentType(contentType string) bool {
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if strings.HasPrefix(mediaType, "text/") {
		return true
	}
	switch mediaType {
	case "application/javascript", "application/json", "application/xml",
		"application/wasm", "image/svg+xml":
		return true
	default:
		return false
	}
}

func addVaryHeader(header http.Header, value string) {
	for _, line := range header.Values("Vary") {
		for _, existing := range strings.Split(line, ",") {
			existing = strings.TrimSpace(existing)
			if existing == "*" || strings.EqualFold(existing, value) {
				return
			}
		}
	}
	header.Add("Vary", value)
}

// matchesIfNoneMatch applies the weak comparison required for GET/HEAD
// conditional requests. It also accepts the wildcard validator.
func matchesIfNoneMatch(values []string, current string) bool {
	for _, value := range values {
		for _, candidate := range strings.Split(value, ",") {
			candidate = strings.TrimSpace(candidate)
			if candidate == "*" || strings.TrimPrefix(candidate, "W/") == strings.TrimPrefix(current, "W/") {
				return true
			}
		}
	}
	return false
}
