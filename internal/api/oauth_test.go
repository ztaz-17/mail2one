package api

import (
	"encoding/json"
	"errors"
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

func TestOAuthCatalogAndSaveProvider(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := core.New(st, config.Config{DataDir: dir, BasePath: "/mail2one"}, nil, nil, log)
	srv := &Server{
		cfg:    config.Config{DataDir: dir, BasePath: "/mail2one", PublicURL: "https://mail.unr.ru"},
		logger: log,
		core:   svc,
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/oauth/catalog", nil)
	rec := httptest.NewRecorder()
	if err := srv.handleOAuthCatalog(rec, req); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("каталог: код %d", rec.Code)
	}
	var catalog struct {
		Providers   []core.OAuthCatalogView `json:"providers"`
		RedirectURI string                  `json:"redirect_uri"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	if catalog.RedirectURI != "https://mail.unr.ru/api/v1/oauth/callback" {
		t.Fatalf("redirect_uri: %q", catalog.RedirectURI)
	}
	configured := map[string]bool{}
	for _, p := range catalog.Providers {
		configured[p.ID] = p.Configured
	}
	if len(catalog.Providers) < 2 || configured["google"] || configured["yandex"] {
		t.Fatalf("каталог до настройки: %+v", catalog.Providers)
	}

	saveReq := httptest.NewRequest(http.MethodPut, "/api/v1/oauth/providers/google", strings.NewReader(`{"client_id":"cid.apps.googleusercontent.com","client_secret":"GOCSPX-test"}`))
	saveReq.SetPathValue("id", "google")
	saveRec := httptest.NewRecorder()
	if err := srv.handleOAuthSaveProvider(saveRec, saveReq); err != nil {
		t.Fatal(err)
	}
	if saveRec.Code != http.StatusOK {
		t.Fatalf("сохранение: код %d: %s", saveRec.Code, saveRec.Body.String())
	}
	if strings.Contains(saveRec.Body.String(), "GOCSPX-test") || strings.Contains(saveRec.Body.String(), "cid.apps") {
		t.Fatalf("секрет не должен возвращаться: %s", saveRec.Body.String())
	}
	rec = httptest.NewRecorder()
	if err := srv.handleOAuthCatalog(rec, req); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	configured = map[string]bool{}
	for _, p := range catalog.Providers {
		configured[p.ID] = p.Configured
	}
	if !configured["google"] || configured["yandex"] {
		t.Fatalf("каталог после настройки: %+v", catalog.Providers)
	}
	providers, err := svc.OAuthProviders()
	if err != nil || len(providers) != 1 || providers[0].ID != "google" {
		t.Fatalf("OAuthProviders: %+v err=%v", providers, err)
	}

	badReq := httptest.NewRequest(http.MethodPut, "/api/v1/oauth/providers/nope", strings.NewReader(`{"client_id":"a","client_secret":"b"}`))
	badReq.SetPathValue("id", "nope")
	badRec := httptest.NewRecorder()
	if err := srv.handleOAuthSaveProvider(badRec, badReq); !errors.Is(err, core.ErrOAuthConfig) {
		t.Fatalf("неизвестный провайдер: %v", err)
	}
}
