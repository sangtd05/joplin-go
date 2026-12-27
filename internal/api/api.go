package api

import (
	"encoding/json"
	"net/http"

	"joplin-go/internal/model"
)

type API struct {
	S       *model.Service
	limiter *loginLimiter
}

func NewRouter(s *model.Service) http.Handler {
	a := &API{S: s, limiter: newLoginLimiter()}
	return a.setupRoutes()
}

const errorIDAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

func newErrorID() string {
	b := make([]byte, 22)
	cryptoRead(b)
	for i := range b {
		b[i] = errorIDAlphabet[int(b[i])%len(errorIDAlphabet)]
	}
	return string(b)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if body != nil {
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(body)
	}
}
