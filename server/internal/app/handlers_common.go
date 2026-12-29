package app

import (
	"log/slog"
	"net/http"

	"s5m-server/internal/httpapi"
)

func writeJSON(w http.ResponseWriter, code int, v any) {
	httpapi.WriteJSON(w, code, v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	slog.Error("API 报错", "code", code, "msg", msg)
	httpapi.WriteJSON(w, code, map[string]string{"error": msg})
}

func decodeLimited(r *http.Request, maxBytes int64, sizeLabel string, v any) error {
	return httpapi.DecodeLimited(r, maxBytes, sizeLabel, v)
}

func decode(r *http.Request, v any) error {
	return decodeLimited(r, maxJSONRequestBody, "2 MiB", v)
}

func decodeErrorStatus(err error) int {
	return httpapi.DecodeErrorStatus(err)
}

const maxJSONRequestBody = httpapi.DefaultMaxJSONRequestBody

var errRequestBodyTooLarge = httpapi.ErrRequestBodyTooLarge
