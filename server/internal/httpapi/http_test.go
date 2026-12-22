package httpapi

import (
    "errors"
    "net/http"
    "net/http/httptest"
    "strings"
    "testing"
)

func TestDecodeLimitedRejectsOversizedBody(t *testing.T) {
    req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"value":"long"}`))
    var target map[string]string
    err := DecodeLimited(req, 5, "5 bytes", &target)
    if !errors.Is(err, ErrRequestBodyTooLarge) { t.Fatalf("expected oversized body error, got %v", err) }
    if got := DecodeErrorStatus(err); got != http.StatusRequestEntityTooLarge { t.Fatalf("status=%d", got) }
}

func TestDecodeLimitedAcceptsValidJSONWithinLimit(t *testing.T) {
    req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"ok":true}`))
    var target struct { OK bool `json:"ok"` }
    if err := DecodeLimited(req, 32, "32 bytes", &target); err != nil { t.Fatal(err) }
    if !target.OK { t.Fatal("decoded value was not populated") }
}

func TestWriteJSONSetsContentTypeAndStatus(t *testing.T) {
    rec := httptest.NewRecorder()
    WriteJSON(rec, http.StatusCreated, map[string]bool{"ok":true})
    if rec.Code != http.StatusCreated { t.Fatalf("status=%d", rec.Code) }
    if got:=rec.Header().Get("Content-Type"); got!="application/json; charset=utf-8" { t.Fatalf("content type=%q",got) }
}

func TestStatusResponseWriterPreservesHijacker(t *testing.T) {
    // Compile-time interface assertion is also maintained by the package.
    var _ http.Hijacker = (*StatusResponseWriter)(nil)
}
