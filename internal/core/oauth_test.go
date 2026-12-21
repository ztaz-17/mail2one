package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mail2one/internal/platform/config"
	"mail2one/internal/store"
)

type oauthMock struct {
	mu          sync.Mutex
	refreshHits int
	tokenCalls  int
}

func (m *oauthMock) handler(t *testing.T) http.Handler {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("form: %v", err)
			return
		}
		if r.Form.Get("client_id") != "cid" || r.Form.Get("client_secret") != "sec" {
			t.Errorf("неверные client creds: %v", r.Form)
		}
		m.mu.Lock()
		m.tokenCalls++
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "access-" + r.Form.Get("code"), "refresh_token": "refresh-1", "expires_in": 3600,
			})
		case "refresh_token":
			m.mu.Lock()
			m.refreshHits++
			m.mu.Unlock()
			if r.Form.Get("refresh_token") != "refresh-1" {
				t.Errorf("неверный refresh_token: %v", r.Form)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-refreshed", "expires_in": 3600})
		default:
			http.Error(w, `{"error":"unsupported_grant_type"}`, 400)
		}
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer access-") {
			http.Error(w, `{"error":"invalid_token"}`, 401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"email": "oauth@example.org"})
	})
	return mux
}

func writeOAuthConfig(t *testing.T, dir, baseURL string) {
	t.Helper()
	cfg := map[string]any{"providers": map[string]any{
		"mock": map[string]any{
			"name": "Mock", "client_id": "cid", "client_secret": "sec",
			"auth_url": baseURL + "/authorize", "token_url": baseURL + "/token", "userinfo_url": baseURL + "/userinfo",
			"scopes": []string{"mail"}, "email_fields": []string{"email"},
			"imap_host": "imap.mock.example", "imap_port": 993, "imap_security": "ssl",
			"smtp_host": "smtp.mock.example", "smtp_port": 465, "smtp_security": "ssl",
		},
	}}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "oauth.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOAuthConnectRefreshAndReconnect(t *testing.T) {
	ctx := context.Background()
	svc := newAuthService(t)
	if err := svc.SetInitialPassword(ctx, "pass"); err != nil {
		t.Fatal(err)
	}
	svc.cfg.DataDir = t.TempDir()
	// В тесте core без sync-процесса: TriggerSync уходит в remote-ветку.
	svc.cfg.Mode = config.ModeCore
	svc.cfg.SyncURL = "http://127.0.0.1:1"
	mock := &oauthMock{}
	srv := httptest.NewServer(mock.handler(t))
	defer srv.Close()
	writeOAuthConfig(t, svc.cfg.DataDir, srv.URL)

	providers, err := svc.OAuthProviders()
	if err != nil || len(providers) != 1 || providers[0].ID != "mock" {
		t.Fatalf("провайдеры: %+v err=%v", providers, err)
	}
	redirectBase := "https://app.example/mail2one"
	authURL, err := svc.OAuthStart(ctx, "mock", 0, redirectBase)
	if err != nil {
		t.Fatalf("OAuthStart: %v", err)
	}
	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	q := parsed.Query()
	redirectURI := redirectBase + "/api/v1/oauth/callback"
	if q.Get("redirect_uri") != redirectURI || q.Get("code_challenge_method") != "S256" || q.Get("state") == "" {
		t.Fatalf("ссылка авторизации: %s", authURL)
	}
	state := q.Get("state")
	result, err := svc.OAuthCallback(ctx, "code-1", state)
	if err != nil {
		t.Fatalf("OAuthCallback: %v", err)
	}
	if !result.Created || result.Email != "oauth@example.org" || result.Provider != "mock" {
		t.Fatalf("результат: %+v", result)
	}
	// Повторный callback с тем же state запрещён.
	if _, err := svc.OAuthCallback(ctx, "code-1", state); !errors.Is(err, ErrOAuthState) {
		t.Fatalf("повторный state: %v", err)
	}

	accounts, err := svc.Accounts(ctx)
	if err != nil || len(accounts) != 1 {
		t.Fatalf("ящики: %+v err=%v", accounts, err)
	}
	if accounts[0].AuthType != "oauth2" || accounts[0].OAuthProvider != "mock" || accounts[0].Email != "oauth@example.org" {
		t.Fatalf("OAuth-ящик в списке: %+v", accounts[0])
	}
	row, err := svc.st.GetAccountOAuth(ctx, result.AccountID)
	if err != nil || row.Provider != "mock" {
		t.Fatalf("oauth row: %+v err=%v", row, err)
	}
	if row.AccessToken == "access-code-1" || row.RefreshToken == "refresh-1" {
		t.Fatal("токены не должны лежать в базе открытым текстом")
	}
	cfg, err := svc.AccountConfig(ctx, result.AccountID)
	if err != nil {
		t.Fatalf("AccountConfig: %v", err)
	}
	if cfg.IMAP.Auth != "xoauth2" || cfg.SMTP.Auth != "xoauth2" || cfg.IMAP.Secret != "access-code-1" ||
		cfg.IMAP.Host != "imap.mock.example" || cfg.SMTP.Host != "smtp.mock.example" || cfg.IMAP.User != "oauth@example.org" {
		t.Fatalf("конфиг OAuth-ящика: %+v", cfg)
	}

	// Истёкший access token обновляется через refresh token.
	row.ExpiresAt = time.Now().Add(-time.Minute)
	if err := svc.st.UpsertAccountOAuth(ctx, row); err != nil {
		t.Fatal(err)
	}
	cfg, err = svc.AccountConfig(ctx, result.AccountID)
	if err != nil {
		t.Fatalf("AccountConfig после истечения: %v", err)
	}
	if cfg.IMAP.Secret != "access-refreshed" {
		t.Fatalf("токен не обновился: %+v", cfg.IMAP)
	}
	mock.mu.Lock()
	refreshHits := mock.refreshHits
	mock.mu.Unlock()
	if refreshHits != 1 {
		t.Fatalf("refresh вызывался %d раз", refreshHits)
	}
	refreshedRow, _ := svc.st.GetAccountOAuth(ctx, result.AccountID)
	if refreshedRow.RefreshToken == "" || refreshedRow.ExpiresAt.Before(time.Now()) {
		t.Fatalf("refresh token потерян: %+v", refreshedRow)
	}

	// Переподключение того же ящика обновляет токены, но не создаёт дубль.
	authURL, err = svc.OAuthStart(ctx, "mock", result.AccountID, redirectBase)
	if err != nil {
		t.Fatalf("OAuthStart reconnect: %v", err)
	}
	parsed, _ = url.Parse(authURL)
	state2 := parsed.Query().Get("state")
	again, err := svc.OAuthCallback(ctx, "code-2", state2)
	if err != nil {
		t.Fatalf("OAuthCallback reconnect: %v", err)
	}
	if again.Created || again.AccountID != result.AccountID {
		t.Fatalf("переподключение: %+v", again)
	}
	accounts, _ = svc.Accounts(ctx)
	if len(accounts) != 1 {
		t.Fatalf("после переподключения ящиков %d", len(accounts))
	}
	cfg, _ = svc.AccountConfig(ctx, result.AccountID)
	if cfg.IMAP.Secret != "access-code-2" {
		t.Fatalf("после переподключения токен: %q", cfg.IMAP.Secret)
	}

	// Неизвестный провайдер.
	if _, err := svc.OAuthStart(ctx, "nope", 0, redirectBase); !errors.Is(err, ErrOAuthProvider) {
		t.Fatalf("неизвестный провайдер: %v", err)
	}
	// Удаление ящика чистит OAuth.
	if err := svc.st.DeleteAccount(ctx, result.AccountID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.st.GetAccountOAuth(ctx, result.AccountID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("oauth после удаления: %v", err)
	}
}
