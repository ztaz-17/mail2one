package api

import (
	"encoding/json"
	"io"
	"net/http"
	"runtime"
)

// version версия сборки. Меняется при релизе.
const version = "0.0.0-skeleton"

// routes описывает маршруты версии v1.
func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", s.handleRoot)
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/version", s.handleVersion)
}

// handleRoot отдаёт временную заглушку, пока нет фронтенда.
// Веб-интерфейс появится отдельно и соберётся в web/.
func (s *Server) handleRoot(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, `<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><title>mail2one</title></head>
<body><h1>mail2one</h1><p>Скелет проекта запущен. Веб-интерфейс в разработке.</p>
<p><a href="api/v1/health">health</a> · <a href="api/v1/version">version</a></p></body></html>`)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
		"mode":   string(s.cfg.Mode),
	})
}

func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"name":    "mail2one",
		"version": version,
		"go":      runtime.Version(),
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// apiHeaders выставляет базовые заголовки безопасности.
// CSP для API минимальный: страницы отдаёт отдельный фронтенд.
func apiHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'")
		next.ServeHTTP(w, r)
	})
}
