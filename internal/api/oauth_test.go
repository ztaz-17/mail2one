package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"mail2one/internal/core"
	"mail2one/internal/platform/config"
	"mail2one/internal/store"
)

func TestPublicBaseURL(t *testing.T) {
	s := &Server{cfg: config.Config{BasePath: "/mail2one"}}
	req := httptest.NewRequest(http.MethodGet, "http://internal/api/v1/oauth/start", nil)
	req.Header.Set("X-Forwarded-Host", "mail.example.org")
	req.Header.Set("X-Forwarded-Proto", "https")
	if got := s.publicBaseURL(req); got != "https://mail.example.org/mail2one" {
		t.Fatalf("publicBaseURL: %q", got)
	}
	s.cfg.PublicURL = "https://fixed.example/mail2one/"
	if got := s.publicBaseURL(req); got != "https://fixed.example/mail2one" {
		t.Fatalf("PublicURL: %q", got)
	}
}

func TestPublicBaseURLRoot(t *testing.T) {
	s := &Server{cfg: config.Config{BasePath: "/"}}
	req := httptest.NewRequest(http.MethodGet, "https://mail.example.org/api/v1/oauth/start", nil)
	req.Host = "mail.example.org"
	req.Header.Set("X-Forwarded-Proto", "https")
	if got := s.publicBaseURL(req); got != "https://mail.example.org" {
		t.Fatalf("корневой publicBaseURL: %q", got)
	}
}

func TestOAuthCallbackRedirectsWithError(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := core.New(st, config.Config{DataDir: dir, BasePath: "/mail2one"}, nil, nil, log)
	srv := &Server{cfg: config.Config{DataDir: dir, BasePath: "/mail2one"}, logger: log, core: svc}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/oauth/callback?code=bad&state=unknown", nil)
	req.Header.Set("X-Forwarded-Host", "mail.example.org")
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	if err := srv.handleOAuthCallback(rec, req); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusFound {
		t.Fatalf("код ответа %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "mail.example.org" || u.Path != "/mail2one/" {
		t.Fatalf("редирект: %s", loc)
	}
	if u.Query().Get("settings") != "accounts" || u.Query().Get("oauth_error") == "" {
		t.Fatalf("параметры редиректа: %s", loc)
	}
	if !strings.Contains(u.Query().Get("oauth_error"), "устарела") {
		t.Fatalf("текст ошибки: %s", u.Query().Get("oauth_error"))
	}
}
