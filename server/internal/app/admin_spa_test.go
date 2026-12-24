package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestAdminSPAFallbackSupportsDirectRouteAndRefresh(t *testing.T) {
	static := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>admin-shell</html>")},
		"app.js":     &fstest.MapFile{Data: []byte("console.log('ok')")},
	}
	handler := serveAdminSPA(static)

	for _, path := range []string{"/", "/dashboard", "/agents/node-1", "/settings/security"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Accept", "text/html,application/xhtml+xml")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "admin-shell") {
				t.Fatalf("GET %s returned %d with body %q", path, response.Code, response.Body.String())
			}
			if got := response.Header().Get("Content-Type"); !strings.Contains(got, "text/html") {
				t.Fatalf("GET %s content type = %q, want HTML", path, got)
			}
		})
	}
}

func TestAdminSPAServesAssetsAndDoesNotMaskMissingAssetsOrAPI(t *testing.T) {
	static := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>admin-shell</html>")},
		"app.js":     &fstest.MapFile{Data: []byte("console.log('ok')")},
	}
	handler := serveAdminSPA(static)

	asset := httptest.NewRecorder()
	handler.ServeHTTP(asset, httptest.NewRequest(http.MethodGet, "/app.js", nil))
	if asset.Code != http.StatusOK || !strings.Contains(asset.Body.String(), "console.log") {
		t.Fatalf("existing asset returned %d: %q", asset.Code, asset.Body.String())
	}

	for _, path := range []string{"/missing.js", "/api/v1/not-found"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept", "text/html")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != http.StatusNotFound {
			t.Fatalf("GET %s returned %d, want 404", path, response.Code)
		}
	}
}

func TestAdminSPAFallbackDoesNotRewriteNonDocumentRequests(t *testing.T) {
	handler := serveAdminSPA(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("admin-shell")}})
	req := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusNotFound {
		t.Fatalf("non-document request returned %d, want 404", response.Code)
	}

	head := httptest.NewRequest(http.MethodHead, "/dashboard", nil)
	head.Header.Set("Accept", "text/html")
	headResponse := httptest.NewRecorder()
	handler.ServeHTTP(headResponse, head)
	if headResponse.Code != http.StatusOK {
		t.Fatalf("HEAD route returned %d, want 200", headResponse.Code)
	}
}

func TestRouterAdminSPAFallbackRetainsNoCacheHeader(t *testing.T) {
	static := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>admin-shell</html>")},
		"app.js":     &fstest.MapFile{Data: []byte("console.log('ok')")},
	}
	handler := (&App{}).Router(static)
	req := httptest.NewRequest(http.MethodGet, "/agents/node-1", nil)
	req.Header.Set("Accept", "text/html")
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, req)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "admin-shell") {
		t.Fatalf("deep admin route returned %d with body %q", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("admin route Cache-Control = %q, want no-cache", got)
	}
	if got := response.Header().Get("ETag"); got == "" {
		t.Fatal("admin route did not include an ETag for safe revalidation")
	}

	assetRequest := httptest.NewRequest(http.MethodGet, "/app.js", nil)
	assetResponse := httptest.NewRecorder()
	handler.ServeHTTP(assetResponse, assetRequest)
	assetETag := assetResponse.Header().Get("ETag")
	if assetResponse.Code != http.StatusOK || assetETag == "" {
		t.Fatalf("static asset returned %d without an ETag", assetResponse.Code)
	}
	if got := assetResponse.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("static asset Cache-Control = %q, want no-cache revalidation", got)
	}
	conditionalRequest := httptest.NewRequest(http.MethodGet, "/app.js", nil)
	conditionalRequest.Header.Set("If-None-Match", assetETag)
	conditionalResponse := httptest.NewRecorder()
	handler.ServeHTTP(conditionalResponse, conditionalRequest)
	if conditionalResponse.Code != http.StatusNotModified || conditionalResponse.Body.Len() != 0 {
		t.Fatalf("unchanged static asset returned %d with body %q, want empty 304", conditionalResponse.Code, conditionalResponse.Body.String())
	}
}

func TestAdminSPAAssetsSupportConditionalRevalidation(t *testing.T) {
	static := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>admin-shell</html>")},
		"app.js":     &fstest.MapFile{Data: []byte("console.log('ok')")},
	}
	handler := serveAdminSPA(static)

	first := httptest.NewRecorder()
	handler.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/app.js", nil))
	if first.Code != http.StatusOK {
		t.Fatalf("initial asset request returned %d, want 200", first.Code)
	}
	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatal("asset response did not include an ETag")
	}

	for _, validator := range []string{etag, "W/" + etag, "*"} {
		req := httptest.NewRequest(http.MethodGet, "/app.js", nil)
		req.Header.Set("If-None-Match", validator)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != http.StatusNotModified || response.Body.Len() != 0 {
			t.Fatalf("conditional request with %q returned %d and %q, want empty 304", validator, response.Code, response.Body.String())
		}
	}

	changed := httptest.NewRequest(http.MethodGet, "/app.js", nil)
	changed.Header.Set("If-None-Match", "\"different-content\"")
	changedResponse := httptest.NewRecorder()
	handler.ServeHTTP(changedResponse, changed)
	if changedResponse.Code != http.StatusOK || !strings.Contains(changedResponse.Body.String(), "console.log") {
		t.Fatalf("non-matching validator returned %d: %q", changedResponse.Code, changedResponse.Body.String())
	}
}
