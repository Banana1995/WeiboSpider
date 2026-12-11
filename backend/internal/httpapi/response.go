package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
)

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func Write(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		slog.Error("http.response.encode_failed", "error", err)
		body = []byte(`{"code":"internal_error","message":"response encoding failed"}`)
		status = http.StatusInternalServerError
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		slog.Debug("http.response.write_failed", "error", err)
	}
}

func etagMatches(header, etag string) bool {
	if header == "" {
		return false
	}
	target := strings.TrimPrefix(etag, "W/")
	for _, part := range strings.Split(header, ",") {
		candidate := strings.TrimSpace(part)
		if candidate == "*" {
			return true
		}
		if strings.TrimPrefix(candidate, "W/") == target {
			return true
		}
	}
	return false
}

// WriteConditional emits a strong ETag for GET/HEAD responses and returns
// 304 Not Modified when If-None-Match matches, saving bandwidth while keeping
// Cache-Control: no-store so clients explicitly control revalidation.
func WriteConditional(w http.ResponseWriter, r *http.Request, status int, value any) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead || status != http.StatusOK {
		Write(w, status, value)
		return
	}
	body, err := json.Marshal(value)
	if err != nil {
		slog.Error("http.response.encode_failed", "error", err)
		Write(w, http.StatusInternalServerError, Error{Code: "internal_error", Message: "response encoding failed"})
		return
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		slog.Debug("http.response.write_failed", "error", err)
	}
}

func Fail(w http.ResponseWriter, status int, code, message string) {
	Write(w, status, Error{Code: code, Message: message})
}

func ReadMethod(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	w.Header().Set("Allow", "GET, HEAD")
	Fail(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	return false
}
