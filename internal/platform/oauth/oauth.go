// Package oauth: OAuth 2.0 (authorization code + PKCE) для почтовых ящиков.
//
// Пакет не знает о базе и сессиях: только конфиг провайдеров, сборка ссылки
// авторизации, обмен кода на токены, обновление токена и получение адреса
// ящика. Секреты клиентов читаются из data/oauth.json и окружения.
package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// StateTTL сколько живёт state между стартом и callback.
	StateTTL = 10 * time.Minute
	// HTTPTimeout таймаут запросов к провайдеру.
	HTTPTimeout = 15 * time.Second
)

// Provider настройки OAuth-провайдера и его почтовых серверов.
type Provider struct {
	ID              string            `json:"-"`
	Name            string            `json:"name"`
	ClientID        string            `json:"client_id"`
	ClientSecret    string            `json:"client_secret,omitempty"`
	AuthURL         string            `json:"auth_url"`
	TokenURL        string            `json:"token_url"`
	UserInfoURL     string            `json:"userinfo_url"`
	Scopes          []string          `json:"scopes"`
	EmailFields     []string          `json:"email_fields,omitempty"`
	IMAPHost        string            `json:"imap_host"`
	IMAPPort        int               `json:"imap_port"`
	IMAPSecurity    string            `json:"imap_security"`
	SMTPHost        string            `json:"smtp_host"`
	SMTPPort        int               `json:"smtp_port"`
	SMTPSecurity    string            `json:"smtp_security"`
	ExtraAuthParams map[string]string `json:"extra_auth_params,omitempty"`
	// TokenAuth: "form" (по умолчанию: client_id/client_secret в теле запроса)
	// или "basic" (HTTP Basic для token endpoint, нужно Mail.ru).
	TokenAuth string `json:"token_auth,omitempty"`
	// UserInfoMethod: GET (по умолчанию) или POST (нужно Mail.ru OIDC).
	UserInfoMethod string `json:"userinfo_method,omitempty"`
}

// Token ответ token endpoint.
type Token struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
}

// ValidUntil сообщает, что access token ещё жив с запасом.
func (t Token) ValidUntil(now time.Time, margin time.Duration) bool {
	return t.AccessToken != "" && t.ExpiresAt.After(now.Add(margin))
}

func defaults() map[string]Provider {
	return map[string]Provider{
		"google": {
			ID: "google", Name: "Google",
			AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token",
			UserInfoURL: "https://openidconnect.googleapis.com/v1/userinfo",
			Scopes:      []string{"openid", "email", "https://mail.google.com/"},
			EmailFields: []string{"email"},
			IMAPHost:    "imap.gmail.com", IMAPPort: 993, IMAPSecurity: "ssl",
			SMTPHost: "smtp.gmail.com", SMTPPort: 465, SMTPSecurity: "ssl",
			ExtraAuthParams: map[string]string{"access_type": "offline", "prompt": "consent"},
		},
		"yandex": {
			ID: "yandex", Name: "Яндекс",
			AuthURL: "https://oauth.yandex.ru/authorize", TokenURL: "https://oauth.yandex.ru/token",
			UserInfoURL: "https://login.yandex.ru/info?format=json",
			Scopes:      []string{"mail:imap_full", "mail:smtp", "login:email", "login:info"},
			EmailFields: []string{"default_email", "email", "emails"},
			IMAPHost:    "imap.yandex.ru", IMAPPort: 993, IMAPSecurity: "ssl",
			SMTPHost: "smtp.yandex.ru", SMTPPort: 465, SMTPSecurity: "ssl",
		},
		"mailru": {
			ID: "mailru", Name: "Mail.ru",
			AuthURL: "https://oauth.mail.ru/login", TokenURL: "https://oauth.mail.ru/token",
			UserInfoURL: "https://oauth.mail.ru/api/v1/oidc/userinfo",
			Scopes:      []string{"openid", "email", "profile", "mail.imap", "offline_access"},
			EmailFields: []string{"email", "default_email", "emails"},
			IMAPHost:    "imap.mail.ru", IMAPPort: 993, IMAPSecurity: "ssl",
			SMTPHost: "smtp.mail.ru", SMTPPort: 465, SMTPSecurity: "ssl",
			ExtraAuthParams: map[string]string{"prompt": "consent"},
			TokenAuth:       "basic", UserInfoMethod: "POST",
		},
		"outlook": {
			ID: "outlook", Name: "Outlook / Microsoft 365",
			AuthURL:     "https://login.microsoftonline.com/common/oauth2/v2.0/authorize",
			TokenURL:    "https://login.microsoftonline.com/common/oauth2/v2.0/token",
			UserInfoURL: "https://graph.microsoft.com/oidc/userinfo",
			Scopes: []string{
				"openid", "profile", "email", "offline_access",
				"https://outlook.office.com/IMAP.AccessAsUser.All",
				"https://outlook.office.com/SMTP.Send",
			},
			EmailFields: []string{"email", "preferred_username", "upn"},
			IMAPHost:    "outlook.office365.com", IMAPPort: 993, IMAPSecurity: "ssl",
			SMTPHost: "smtp.office365.com", SMTPPort: 587, SMTPSecurity: "starttls",
		},
	}
}

type fileConfig struct {
	Providers map[string]Provider `json:"providers"`
}

// ErrUnknownProvider неизвестный id провайдера при сохранении настроек.
var ErrUnknownProvider = errors.New("oauth: неизвестный провайдер")

// Load собирает настроенных провайдеров: встроенные пресеты + data/oauth.json
// (если есть) + переменные окружения MAIL2ONE_OAUTH_<ID>_CLIENT_ID/SECRET.
// Возвращаются только настроенные провайдеры (есть client_id и адреса).
func Load(dataDir string) ([]Provider, error) {
	all, err := All(dataDir)
	if err != nil {
		return nil, err
	}
	out := make([]Provider, 0, len(all))
	for _, p := range all {
		if p.Configured() {
			out = append(out, p)
		}
	}
	return out, nil
}

// All возвращает все известные провайдеры: встроенные пресеты, записи из
// data/oauth.json и переменные окружения, включая ещё не настроенные. Нужен
// форме добавления поставщика, чтобы показать список доступных.
func All(dataDir string) ([]Provider, error) {
	all := defaults()
	path := filepath.Join(dataDir, "oauth.json")
	if raw, err := os.ReadFile(path); err == nil {
		var file fileConfig
		if err := json.Unmarshal(raw, &file); err != nil {
			return nil, fmt.Errorf("oauth: разбор %s: %w", path, err)
		}
		for id, p := range file.Providers {
			id = strings.ToLower(strings.TrimSpace(id))
			if id == "" {
				continue
			}
			p.ID = id
			if base, ok := all[id]; ok {
				p = mergeProvider(base, p)
			} else if p.Name == "" {
				p.Name = id
			}
			all[id] = p
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("oauth: чтение %s: %w", path, err)
	}

	ids := make([]string, 0, len(all))
	for id := range all {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]Provider, 0, len(ids))
	for _, id := range ids {
		p := all[id]
		prefix := "MAIL2ONE_OAUTH_" + strings.ToUpper(strings.ReplaceAll(id, "-", "_")) + "_"
		if v := strings.TrimSpace(os.Getenv(prefix + "CLIENT_ID")); v != "" {
			p.ClientID = v
		}
		if v := strings.TrimSpace(os.Getenv(prefix + "CLIENT_SECRET")); v != "" {
			p.ClientSecret = v
		}
		out = append(out, p)
	}
	return out, nil
}

// mergeProvider накладывает поля из файла на встроенный пресет, не затирая
// заданные значения пустыми.
func mergeProvider(base, over Provider) Provider {
	if over.Name != "" {
		base.Name = over.Name
	}
	if over.ClientID != "" {
		base.ClientID = over.ClientID
	}
	if over.ClientSecret != "" {
		base.ClientSecret = over.ClientSecret
	}
	if over.AuthURL != "" {
		base.AuthURL = over.AuthURL
	}
	if over.TokenURL != "" {
		base.TokenURL = over.TokenURL
	}
	if over.UserInfoURL != "" {
		base.UserInfoURL = over.UserInfoURL
	}
	if len(over.Scopes) > 0 {
		base.Scopes = over.Scopes
	}
	if len(over.EmailFields) > 0 {
		base.EmailFields = over.EmailFields
	}
	if over.IMAPHost != "" {
		base.IMAPHost = over.IMAPHost
	}
	if over.IMAPPort != 0 {
		base.IMAPPort = over.IMAPPort
	}
	if over.IMAPSecurity != "" {
		base.IMAPSecurity = over.IMAPSecurity
	}
	if over.SMTPHost != "" {
		base.SMTPHost = over.SMTPHost
	}
	if over.SMTPPort != 0 {
		base.SMTPPort = over.SMTPPort
	}
	if over.SMTPSecurity != "" {
		base.SMTPSecurity = over.SMTPSecurity
	}
	if over.TokenAuth != "" {
		base.TokenAuth = over.TokenAuth
	}
	if over.UserInfoMethod != "" {
		base.UserInfoMethod = over.UserInfoMethod
	}
	if len(over.ExtraAuthParams) > 0 {
		merged := make(map[string]string, len(base.ExtraAuthParams)+len(over.ExtraAuthParams))
		for k, v := range base.ExtraAuthParams {
			merged[k] = v
		}
		for k, v := range over.ExtraAuthParams {
			merged[k] = v
		}
		base.ExtraAuthParams = merged
	}
	base.ID = over.ID
	return base
}

var saveProviderMu sync.Mutex

// validProviderID: строчная латиница, цифры, точка, дефис, подчёркивание.
// ID попадает в имя переменной окружения и в путь API, поэтому без пробелов
// и слэшей.
func validProviderID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
		case r == '.' || r == '-' || r == '_':
		default:
			return false
		}
	}
	return true
}

// SaveProvider оставлен для простого сохранения client_id/client_secret:
// остальные поля берутся из пресета или существующей записи.
func SaveProvider(dataDir, id, clientID, clientSecret string) error {
	return SaveProviderConfig(dataDir, Provider{ID: id, ClientID: clientID, ClientSecret: clientSecret})
}

// SaveProviderConfig сохраняет провайдера в data/oauth.json: пресет,
// существующую запись и переданные поля. Пустые поля не затирают уже
// заданные значения (кроме случаев, когда провайдер новый). Файл пишется
// атомарно с правами 0600; Load читает его на каждый запрос, перезапуск не
// нужен. Полностью новый провайдер допустим, только если переданы его
// OAuth-адреса и почтовые серверы; иначе возвращается ErrUnknownProvider.
func SaveProviderConfig(dataDir string, in Provider) error {
	in.Name = strings.TrimSpace(in.Name)
	in.ClientID = strings.TrimSpace(in.ClientID)
	in.ClientSecret = strings.TrimSpace(in.ClientSecret)
	in.AuthURL = strings.TrimSpace(in.AuthURL)
	in.TokenURL = strings.TrimSpace(in.TokenURL)
	in.UserInfoURL = strings.TrimSpace(in.UserInfoURL)
	in.IMAPHost = strings.TrimSpace(in.IMAPHost)
	in.IMAPSecurity = strings.TrimSpace(in.IMAPSecurity)
	in.SMTPHost = strings.TrimSpace(in.SMTPHost)
	in.SMTPSecurity = strings.TrimSpace(in.SMTPSecurity)
	in.TokenAuth = strings.TrimSpace(in.TokenAuth)
	in.UserInfoMethod = strings.TrimSpace(in.UserInfoMethod)
	in.Scopes = trimList(in.Scopes)
	in.EmailFields = trimList(in.EmailFields)
	if len(in.ExtraAuthParams) > 0 {
		params := make(map[string]string, len(in.ExtraAuthParams))
		for k, v := range in.ExtraAuthParams {
			if key := strings.TrimSpace(k); key != "" {
				params[key] = strings.TrimSpace(v)
			}
		}
		in.ExtraAuthParams = params
	}
	if in.ClientID == "" {
		return errors.New("oauth: нужен client_id")
	}
	id := strings.ToLower(strings.TrimSpace(in.ID))
	if id == "" {
		return errors.New("oauth: пустой id провайдера")
	}
	if !validProviderID(id) {
		return errors.New("oauth: id провайдера: латиница, цифры, точка, дефис, подчёркивание")
	}
	saveProviderMu.Lock()
	defer saveProviderMu.Unlock()

	path := filepath.Join(dataDir, "oauth.json")
	file := fileConfig{Providers: map[string]Provider{}}
	if raw, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(raw, &file); err != nil {
			return fmt.Errorf("oauth: разбор %s: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("oauth: чтение %s: %w", path, err)
	}
	if file.Providers == nil {
		file.Providers = map[string]Provider{}
	}
	preset, hasPreset := defaults()[id]
	existing, hasExisting := file.Providers[id]
	if !hasPreset && !hasExisting && in.AuthURL == "" && in.TokenURL == "" && in.UserInfoURL == "" && in.IMAPHost == "" && in.SMTPHost == "" {
		return fmt.Errorf("%w: %s", ErrUnknownProvider, id)
	}

	base := Provider{ID: id}
	if hasPreset {
		base = preset
	}
	if hasExisting {
		if hasPreset {
			base = mergeProvider(base, existing)
		} else {
			base = existing
			base.ID = id
		}
	}
	in.ID = id
	merged := mergeProvider(base, in)
	merged.ID = id
	if merged.Name == "" {
		merged.Name = id
	}
	// Секрет при редактировании можно не вводить заново: он сохраняется из
	// файла, а если задан только окружением - считаем, что он есть.
	secretSatisfied := merged.ClientSecret != ""
	if !secretSatisfied {
		prefix := "MAIL2ONE_OAUTH_" + strings.ToUpper(strings.ReplaceAll(id, "-", "_")) + "_"
		secretSatisfied = strings.TrimSpace(os.Getenv(prefix+"CLIENT_SECRET")) != ""
	}
	merged.TokenAuth = strings.ToLower(strings.TrimSpace(merged.TokenAuth))
	if merged.TokenAuth == "" {
		merged.TokenAuth = "form"
	}
	if merged.TokenAuth != "form" && merged.TokenAuth != "basic" {
		return errors.New("oauth: token_auth должен быть form или basic")
	}
	merged.UserInfoMethod = strings.ToUpper(strings.TrimSpace(merged.UserInfoMethod))
	if merged.UserInfoMethod == "" {
		merged.UserInfoMethod = http.MethodGet
	}
	if merged.UserInfoMethod != http.MethodGet && merged.UserInfoMethod != http.MethodPost {
		return errors.New("oauth: userinfo_method должен быть GET или POST")
	}
	if merged.ClientID == "" {
		return errors.New("oauth: нужен client_id")
	}
	if !secretSatisfied {
		return errors.New("oauth: нужен client_secret")
	}
	if merged.AuthURL == "" || merged.TokenURL == "" || merged.UserInfoURL == "" {
		return errors.New("oauth: нужны auth_url, token_url и userinfo_url")
	}
	if merged.IMAPHost == "" || merged.IMAPPort <= 0 || merged.SMTPHost == "" || merged.SMTPPort <= 0 {
		return errors.New("oauth: нужны IMAP/SMTP host и port")
	}
	merged.IMAPSecurity = strings.ToLower(strings.TrimSpace(merged.IMAPSecurity))
	merged.SMTPSecurity = strings.ToLower(strings.TrimSpace(merged.SMTPSecurity))
	if merged.IMAPSecurity == "" {
		merged.IMAPSecurity = "ssl"
	}
	if merged.SMTPSecurity == "" {
		merged.SMTPSecurity = "ssl"
	}
	file.Providers[id] = merged
	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("oauth: сериализация: %w", err)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("oauth: каталог данных: %w", err)
	}
	tmp, err := os.CreateTemp(dataDir, ".oauth-*.json")
	if err != nil {
		return fmt.Errorf("oauth: временный файл: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("oauth: права файла: %w", err)
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("oauth: запись: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("oauth: синхронизация: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("oauth: закрытие: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("oauth: сохранение %s: %w", path, err)
	}
	return nil
}

func trimList(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if value := strings.TrimSpace(item); value != "" {
			out = append(out, value)
		}
	}
	return out
}

// Configured проверяет, что провайдер готов к использованию.
func (p Provider) Configured() bool {
	return p.ClientID != "" && p.AuthURL != "" && p.TokenURL != "" && p.UserInfoURL != "" &&
		p.IMAPHost != "" && p.IMAPPort > 0 && p.SMTPHost != "" && p.SMTPPort > 0
}

// Find ищет провайдера по id.
func Find(providers []Provider, id string) (Provider, bool) {
	for _, p := range providers {
		if strings.EqualFold(p.ID, id) {
			return p, true
		}
	}
	return Provider{}, false
}

// NewVerifier генерирует PKCE code_verifier.
func NewVerifier() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("oauth: verifier: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// Challenge считает S256 code_challenge.
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// NewState генерирует непредсказуемый state.
func NewState() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("oauth: state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// AuthorizationURL собирает ссылку на согласие провайдера.
func AuthorizationURL(p Provider, redirectURI, state, verifier string) string {
	values := url.Values{}
	values.Set("response_type", "code")
	values.Set("client_id", p.ClientID)
	values.Set("redirect_uri", redirectURI)
	values.Set("scope", strings.Join(p.Scopes, " "))
	values.Set("state", state)
	values.Set("code_challenge", Challenge(verifier))
	values.Set("code_challenge_method", "S256")
	for k, v := range p.ExtraAuthParams {
		if values.Get(k) == "" {
			values.Set(k, v)
		}
	}
	u, err := url.Parse(p.AuthURL)
	if err != nil {
		return p.AuthURL
	}
	existing := u.Query()
	for k, vals := range values {
		existing[k] = vals
	}
	u.RawQuery = existing.Encode()
	return u.String()
}

// Exchange меняет authorization code на токены.
func (p Provider) Exchange(ctx context.Context, client *http.Client, code, verifier, redirectURI string) (Token, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("code_verifier", verifier)
	if p.TokenAuth != "basic" {
		form.Set("client_id", p.ClientID)
		if p.ClientSecret != "" {
			form.Set("client_secret", p.ClientSecret)
		}
	}
	return p.tokenRequest(ctx, client, form)
}

// Refresh обновляет access token по refresh token.
func (p Provider) Refresh(ctx context.Context, client *http.Client, refreshToken string) (Token, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", p.ClientID)
	if p.TokenAuth != "basic" && p.ClientSecret != "" {
		form.Set("client_secret", p.ClientSecret)
	}
	return p.tokenRequest(ctx, client, form)
}

func (p Provider) tokenRequest(ctx context.Context, client *http.Client, form url.Values) (Token, error) {
	if client == nil {
		client = &http.Client{Timeout: HTTPTimeout}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, fmt.Errorf("oauth: запрос токена: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if p.TokenAuth == "basic" {
		req.SetBasicAuth(p.ClientID, p.ClientSecret)
	}
	resp, err := client.Do(req)
	if err != nil {
		return Token{}, fmt.Errorf("oauth: token endpoint %s: %w", p.TokenURL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Token{}, fmt.Errorf("oauth: чтение ответа токена: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Token{}, providerError("токен", resp.StatusCode, body)
	}
	var raw struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Token{}, fmt.Errorf("oauth: ответ токена не JSON: %w", err)
	}
	if raw.AccessToken == "" {
		return Token{}, errors.New("oauth: провайдер не вернул access_token")
	}
	if raw.ExpiresIn <= 0 {
		raw.ExpiresIn = 3600
	}
	return Token{
		AccessToken: raw.AccessToken, RefreshToken: raw.RefreshToken,
		ExpiresAt: time.Now().Add(time.Duration(raw.ExpiresIn) * time.Second),
	}, nil
}

// UserEmail получает адрес ящика из userinfo endpoint.
func (p Provider) UserEmail(ctx context.Context, client *http.Client, accessToken string) (string, error) {
	if client == nil {
		client = &http.Client{Timeout: HTTPTimeout}
	}
	method := http.MethodGet
	if strings.EqualFold(p.UserInfoMethod, http.MethodPost) {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, p.UserInfoURL, nil)
	if err != nil {
		return "", fmt.Errorf("oauth: запрос профиля: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("oauth: профиль %s: %w", p.UserInfoURL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("oauth: чтение профиля: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", providerError("профиль", resp.StatusCode, body)
	}
	var data map[string]any
	if err := json.Unmarshal(body, &data); err != nil {
		return "", fmt.Errorf("oauth: профиль не JSON: %w", err)
	}
	fields := p.EmailFields
	if len(fields) == 0 {
		fields = []string{"email", "default_email", "emails"}
	}
	for _, field := range fields {
		if email := emailFromValue(data[field]); email != "" {
			return email, nil
		}
	}
	return "", errors.New("oauth: провайдер не вернул адрес ящика")
}

func emailFromValue(value any) string {
	switch v := value.(type) {
	case string:
		return normalizeEmail(v)
	case []any:
		for _, item := range v {
			if email := emailFromValue(item); email != "" {
				return email
			}
		}
	case map[string]any:
		for _, key := range []string{"email", "address", "value"} {
			if email := emailFromValue(v[key]); email != "" {
				return email
			}
		}
	}
	return ""
}

func normalizeEmail(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if addr, err := mail.ParseAddress(raw); err == nil {
		raw = addr.Address
	}
	if !strings.Contains(raw, "@") {
		return ""
	}
	return strings.ToLower(raw)
}

func providerError(stage string, status int, body []byte) error {
	var payload struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
		Message          string `json:"message"`
	}
	_ = json.Unmarshal(body, &payload)
	detail := payload.ErrorDescription
	if detail == "" {
		detail = payload.Error
	}
	if detail == "" {
		detail = payload.Message
	}
	if detail == "" {
		detail = strings.TrimSpace(string(body))
		if len(detail) > 200 {
			detail = detail[:200]
		}
	}
	return fmt.Errorf("oauth: %s: HTTP %d: %s", stage, status, detail)
}
