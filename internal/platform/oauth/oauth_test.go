package oauth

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
	"testing"
	"time"
)

func TestAuthorizationURLAndPKCE(t *testing.T) {
	providers, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 0 {
		t.Fatalf("без client_id провайдеры не должны быть доступны: %+v", providers)
	}
	p := Provider{ID: "mock", Name: "Mock", ClientID: "cid", AuthURL: "https://auth.example/authorize",
		Scopes: []string{"mail", "offline"}, ExtraAuthParams: map[string]string{"access_type": "offline"}}
	verifier := "test-verifier-1234567890"
	state := "test-state"
	raw := AuthorizationURL(p, "https://app.example/api/v1/oauth/callback", state, verifier)
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("client_id") != "cid" || q.Get("state") != state || q.Get("response_type") != "code" {
		t.Fatalf("неверные параметры авторизации: %v", q)
	}
	if q.Get("code_challenge") != Challenge(verifier) || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("PKCE неверный: %v", q)
	}
	if q.Get("scope") != "mail offline" || q.Get("access_type") != "offline" {
		t.Fatalf("scope/extra неверные: %v", q)
	}
}

func TestLoadMergesFileAndEnv(t *testing.T) {
	dir := t.TempDir()
	file := map[string]any{"providers": map[string]any{
		"google": map[string]any{"client_id": "file-id", "client_secret": "file-secret"},
		"custom": map[string]any{
			"name": "Custom", "client_id": "cid", "client_secret": "sec",
			"auth_url": "https://auth.example/a", "token_url": "https://auth.example/t", "userinfo_url": "https://auth.example/u",
			"imap_host": "imap.example", "imap_port": 993, "smtp_host": "smtp.example", "smtp_port": 465,
			"email_fields": []string{"mail"},
		},
	}}
	raw, _ := json.Marshal(file)
	if err := os.WriteFile(filepath.Join(dir, "oauth.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAIL2ONE_OAUTH_GOOGLE_CLIENT_ID", "env-id")
	providers, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 2 {
		t.Fatalf("ожидались google и custom: %+v", providers)
	}
	google, _ := Find(providers, "google")
	if google.ClientID != "env-id" || google.ClientSecret != "file-secret" {
		t.Fatalf("окружение/файл не смержились: %+v", google)
	}
	if google.IMAPHost != "imap.gmail.com" {
		t.Fatalf("пресет потерян: %+v", google)
	}
	custom, ok := Find(providers, "custom")
	if !ok || custom.Name != "Custom" || !custom.Configured() {
		t.Fatalf("custom не загружен: %+v", custom)
	}
}

func TestExchangeRefreshAndUserEmail(t *testing.T) {
	var refreshCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if r.Form.Get("client_id") != "cid" || r.Form.Get("client_secret") != "sec" {
				t.Errorf("клиент не передан: %v", r.Form)
			}
			w.Header().Set("Content-Type", "application/json")
			switch r.Form.Get("grant_type") {
			case "authorization_code":
				if r.Form.Get("code") != "code-1" || r.Form.Get("code_verifier") != "verifier" || r.Form.Get("redirect_uri") != "https://app/cb" {
					t.Errorf("неверный обмен кода: %v", r.Form)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 3600})
			case "refresh_token":
				refreshCalls++
				if r.Form.Get("refresh_token") != "refresh-1" {
					t.Errorf("неверный refresh: %v", r.Form)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-2", "expires_in": 3600})
			default:
				http.Error(w, "bad grant", 400)
			}
		case "/userinfo":
			if r.Header.Get("Authorization") != "Bearer access-1" {
				http.Error(w, "no auth", 401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"default_email": "User@Example.org", "emails": []string{"other@example.org"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p := Provider{ID: "mock", ClientID: "cid", ClientSecret: "sec", TokenURL: srv.URL + "/token", UserInfoURL: srv.URL + "/userinfo", EmailFields: []string{"default_email"}}
	token, err := p.Exchange(context.Background(), srv.Client(), "code-1", "verifier", "https://app/cb")
	if err != nil {
		t.Fatal(err)
	}
	if token.AccessToken != "access-1" || token.RefreshToken != "refresh-1" || !token.ExpiresAt.After(time.Now().Add(30*time.Minute)) {
		t.Fatalf("неверный токен: %+v", token)
	}
	email, err := p.UserEmail(context.Background(), srv.Client(), token.AccessToken)
	if err != nil || email != "user@example.org" {
		t.Fatalf("email=%q err=%v", email, err)
	}
	refreshed, err := p.Refresh(context.Background(), srv.Client(), token.RefreshToken)
	if err != nil || refreshed.AccessToken != "access-2" || refreshCalls != 1 {
		t.Fatalf("refresh: %+v err=%v calls=%d", refreshed, err, refreshCalls)
	}
}

func TestUserEmailRejectsBadToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"invalid_token"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()
	p := Provider{UserInfoURL: srv.URL, EmailFields: []string{"email"}}
	if _, err := p.UserEmail(context.Background(), srv.Client(), "bad"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("ожидалась ошибка 401: %v", err)
	}
}

func TestSaveProviderWritesFileAndPreservesOthers(t *testing.T) {
	dir := t.TempDir()
	// Заранее есть кастомный провайдер и заготовка google без секрета.
	initial := map[string]any{"providers": map[string]any{
		"google": map[string]any{"name": "Google Custom"},
		"custom": map[string]any{
			"name": "Custom", "client_id": "cid", "client_secret": "sec",
			"auth_url": "https://auth.example/a", "token_url": "https://auth.example/t", "userinfo_url": "https://auth.example/u",
			"imap_host": "imap.example", "imap_port": 993, "smtp_host": "smtp.example", "smtp_port": 465,
			"email_fields": []string{"mail"},
		},
	}}
	raw, _ := json.Marshal(initial)
	if err := os.WriteFile(filepath.Join(dir, "oauth.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := SaveProvider(dir, "Google", " new-id ", " new-secret "); err != nil {
		t.Fatalf("SaveProvider: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, "oauth.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("права oauth.json: %o", info.Mode().Perm())
	}
	all, err := All(dir)
	if err != nil {
		t.Fatal(err)
	}
	google, ok := Find(all, "google")
	if !ok || google.ClientID != "new-id" || google.ClientSecret != "new-secret" || google.Name != "Google Custom" {
		t.Fatalf("google не сохранён/не смержен: %+v", google)
	}
	if google.IMAPHost != "imap.gmail.com" || google.AuthURL == "" {
		t.Fatalf("пресет google потерян: %+v", google)
	}
	custom, ok := Find(all, "custom")
	if !ok || custom.ClientID != "cid" || custom.ClientSecret != "sec" {
		t.Fatalf("кастомный провайдер потерян: %+v", custom)
	}

	// Яндекс ещё не настроен, но его можно добавить.
	if err := SaveProvider(dir, "yandex", "yid", "ysecret"); err != nil {
		t.Fatalf("SaveProvider yandex: %v", err)
	}
	providers, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 3 {
		t.Fatalf("ожидались google, yandex, custom: %+v", providers)
	}

	if err := SaveProvider(dir, "nope", "id", "secret"); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("неизвестный провайдер: %v", err)
	}
	if err := SaveProvider(dir, "google", "", "secret"); err == nil {
		t.Fatal("пустой client_id должен отклоняться")
	}
}

func TestPresetsAndCustomProviderConfig(t *testing.T) {
	all, err := All(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mailru, ok := Find(all, "mailru")
	if !ok || mailru.TokenAuth != "basic" || mailru.UserInfoMethod != "POST" || mailru.IMAPHost != "imap.mail.ru" {
		t.Fatalf("пресет mailru: %+v", mailru)
	}
	if mailru.Configured() {
		t.Fatal("mailru без client_id не должен быть настроен")
	}
	outlook, ok := Find(all, "outlook")
	if !ok || outlook.IMAPHost != "outlook.office365.com" || outlook.SMTPPort != 587 || outlook.SMTPSecurity != "starttls" {
		t.Fatalf("пресет outlook: %+v", outlook)
	}

	dir := t.TempDir()
	custom := Provider{
		ID: "custom-mail", Name: "Custom Mail", ClientID: "cid", ClientSecret: "sec",
		AuthURL: "https://auth.example/a", TokenURL: "https://auth.example/t", UserInfoURL: "https://auth.example/u",
		Scopes: []string{"openid", "mail"}, EmailFields: []string{"email"},
		IMAPHost: "imap.example", IMAPPort: 993, IMAPSecurity: "ssl",
		SMTPHost: "smtp.example", SMTPPort: 587, SMTPSecurity: "starttls",
	}
	if err := SaveProviderConfig(dir, custom); err != nil {
		t.Fatalf("SaveProviderConfig custom: %v", err)
	}
	providers, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := Find(providers, "custom-mail")
	if !ok || !got.Configured() || got.Name != "Custom Mail" || got.IMAPHost != "imap.example" || got.TokenAuth != "form" || got.UserInfoMethod != "GET" {
		t.Fatalf("custom после сохранения: %+v", got)
	}
	// Редактирование без секрета сохраняет старый секрет и меняет имя.
	if err := SaveProviderConfig(dir, Provider{ID: "custom-mail", Name: "Custom Mail 2", ClientID: "cid2"}); err != nil {
		t.Fatalf("редактирование custom: %v", err)
	}
	providers, _ = Load(dir)
	got, _ = Find(providers, "custom-mail")
	if got.Name != "Custom Mail 2" || got.ClientID != "cid2" || got.ClientSecret != "sec" || got.AuthURL != "https://auth.example/a" {
		t.Fatalf("редактирование сохранило не всё: %+v", got)
	}
	// Новый провайдер без адресов и серверов отклоняется как неизвестный.
	if err := SaveProviderConfig(dir, Provider{ID: "ghost", ClientID: "id", ClientSecret: "secret"}); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("ghost: %v", err)
	}
	// Неполная конфигурация нового провайдера отклоняется.
	if err := SaveProviderConfig(dir, Provider{ID: "half", AuthURL: "https://a", ClientID: "id", ClientSecret: "secret"}); err == nil {
		t.Fatal("неполный custom должен отклоняться")
	}
}

func TestBasicTokenAuthAndPostUserinfo(t *testing.T) {
	var sawRefresh bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			user, pass, ok := r.BasicAuth()
			if !ok || user != "cid" || pass != "sec" {
				t.Errorf("нужен Basic auth cid:sec, получили %v %q", ok, user)
			}
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if r.Form.Get("client_secret") != "" {
				t.Errorf("client_secret не должен быть в форме при basic: %v", r.Form)
			}
			w.Header().Set("Content-Type", "application/json")
			if r.Form.Get("grant_type") == "refresh_token" {
				sawRefresh = true
				if r.Form.Get("client_id") != "cid" {
					t.Errorf("refresh без client_id: %v", r.Form)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-2", "refresh_token": "refresh-2", "expires_in": 3600})
				return
			}
			if r.Form.Get("client_id") != "" {
				t.Errorf("authorization_code при basic не должен слать client_id в форме: %v", r.Form)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 3600})
		case "/userinfo":
			if r.Method != http.MethodPost {
				t.Errorf("userinfo должен быть POST, получили %s", r.Method)
			}
			if r.Header.Get("Authorization") != "Bearer access-1" {
				t.Errorf("userinfo без токена: %q", r.Header.Get("Authorization"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "user@mail.ru"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p := Provider{
		ID: "mailru", ClientID: "cid", ClientSecret: "sec",
		TokenURL: srv.URL + "/token", UserInfoURL: srv.URL + "/userinfo",
		TokenAuth: "basic", UserInfoMethod: "POST", EmailFields: []string{"email"},
	}
	token, err := p.Exchange(context.Background(), srv.Client(), "code-1", "verifier", "https://app/cb")
	if err != nil || token.AccessToken != "access-1" || token.RefreshToken != "refresh-1" {
		t.Fatalf("Exchange: %+v err=%v", token, err)
	}
	email, err := p.UserEmail(context.Background(), srv.Client(), token.AccessToken)
	if err != nil || email != "user@mail.ru" {
		t.Fatalf("UserEmail: %q err=%v", email, err)
	}
	refreshed, err := p.Refresh(context.Background(), srv.Client(), token.RefreshToken)
	if err != nil || refreshed.AccessToken != "access-2" || !sawRefresh {
		t.Fatalf("Refresh: %+v err=%v", refreshed, err)
	}
}
