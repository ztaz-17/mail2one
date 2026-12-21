package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mail2one/internal/core"
	"mail2one/internal/platform/config"
	"mail2one/internal/security"
	"mail2one/internal/store"
)

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// TestWebReadsLocalAndProxiesWrites: web-процесс читает SQLite read-only сам
// (GET branding), а сессии, темы и мутации пересылает в core.
func TestWebReadsLocalAndProxiesWrites(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	token := "web-test-token"
	csrf := "web-test-csrf"
	if err := st.CreateSession(context.Background(), security.HashToken(token), csrf, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var proxied []string
	coreSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		proxied = append(proxied, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"proxied":true}`)
	}))
	defer coreSrv.Close()

	ro, err := store.OpenReadOnly(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	svc := core.NewReadOnly(ro, config.Config{DataDir: dir, BasePath: "/mail2one"}, quietLogger())
	cfg := config.Config{DataDir: dir, BasePath: "/mail2one", Addr: "127.0.0.1:0"}
	srv := NewWeb(cfg, quietLogger(), svc, coreSrv.URL)
	handler := srv.Handler()
	// SSE читается из SQLite-Outbox локально, в core не проксируется.
	if srv.proxyRequest(httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)) {
		t.Fatal("SSE не должен проксироваться в core")
	}
	if !srv.proxyRequest(httptest.NewRequest(http.MethodGet, "/api/v1/oauth/callback?code=x&state=y", nil)) {
		t.Fatal("OAuth callback должен проксироваться в core")
	}

	do := func(method, path string, withCookie bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		if withCookie {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// GET branding читается из локальной read-only базы, в core не уходит.
	if rec := do(http.MethodGet, "/api/v1/branding", true); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "mail2one") {
		t.Fatalf("GET branding: %d %s", rec.Code, rec.Body.String())
	}
	// Сессия, темы и мутация проксируются в core.
	do(http.MethodGet, "/api/v1/session", false)
	do(http.MethodGet, "/api/v1/themes", false)
	do(http.MethodGet, "/api/v1/oauth/providers", false)
	do(http.MethodPost, "/api/v1/messages/bulk", true)
	do(http.MethodPut, "/api/v1/preferences", true)

	mu.Lock()
	got := strings.Join(proxied, "; ")
	mu.Unlock()
	for _, want := range []string{"GET /api/v1/session", "GET /api/v1/themes", "GET /api/v1/oauth/providers", "POST /api/v1/messages/bulk", "PUT /api/v1/preferences"} {
		if !strings.Contains(got, want) {
			t.Fatalf("запрос %q не ушёл в core: %s", want, got)
		}
	}
	if strings.Contains(got, "GET /api/v1/branding") {
		t.Fatalf("GET branding не должен уходить в core: %s", got)
	}
}

// TestStaticHandlerServesSPAAndSecurityHeaders: web сам отдаёт фронтенд из dist.
func TestStaticHandlerServesSPAAndSecurityHeaders(t *testing.T) {
	dir := t.TempDir()
	dist := filepath.Join(dir, "dist")
	if err := os.MkdirAll(filepath.Join(dist, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<html>ok</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "assets", "app.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	handler := NewStaticHandler("/mail2one", dist)

	for _, tc := range []struct {
		path   string
		status int
		body   string
		header string
	}{
		{"/mail2one/", http.StatusOK, "<html>ok</html>", "Content-Security-Policy"},
		{"/mail2one/assets/app.js", http.StatusOK, "console.log(1)", "Content-Type"},
		{"/mail2one/?virtual=custom%3A7&message=1", http.StatusOK, "<html>ok</html>", "Content-Security-Policy"},
		{"/other/", http.StatusNotFound, "", ""},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("%s: код %d, ожидали %d", tc.path, rec.Code, tc.status)
		}
		if tc.body != "" && !strings.Contains(rec.Body.String(), tc.body) {
			t.Fatalf("%s: тело %q", tc.path, rec.Body.String())
		}
		if tc.header != "" && rec.Header().Get(tc.header) == "" {
			t.Fatalf("%s: нет заголовка %s", tc.path, tc.header)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/mail2one/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST статики: %d", rec.Code)
	}
}
