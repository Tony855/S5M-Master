package httpapi

import (
    "bufio"
    "encoding/json"
    "errors"
    "fmt"
    "io"
    "net"
    "net/http"
)

const DefaultMaxJSONRequestBody = 2 << 20

var ErrRequestBodyTooLarge = errors.New("请求体超过大小限制")

func WriteJSON(w http.ResponseWriter, code int, v any) {
    w.Header().Set("Content-Type", "application/json; charset=utf-8")
    w.WriteHeader(code)
    _ = json.NewEncoder(w).Encode(v)
}

func DecodeLimited(r *http.Request, maxBytes int64, sizeLabel string, v any) error {
    if maxBytes <= 0 {
        return errors.New("请求体大小限制无效")
    }
    body, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
    if err != nil { return err }
    if int64(len(body)) > maxBytes {
        return fmt.Errorf("%w: %s", ErrRequestBodyTooLarge, sizeLabel)
    }
    return json.Unmarshal(body, v)
}

func DecodeErrorStatus(err error) int {
    if errors.Is(err, ErrRequestBodyTooLarge) { return http.StatusRequestEntityTooLarge }
    return http.StatusBadRequest
}

type StatusResponseWriter struct {
    http.ResponseWriter
    Status int
}

func (w *StatusResponseWriter) WriteHeader(status int) {
    w.Status = status
    w.ResponseWriter.WriteHeader(status)
}

func (w *StatusResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
    hijacker, ok := w.ResponseWriter.(http.Hijacker)
    if !ok { return nil, nil, fmt.Errorf("底层 ResponseWriter 不支持 HTTP Hijacker") }
    return hijacker.Hijack()
}

var _ http.Hijacker = (*StatusResponseWriter)(nil)
