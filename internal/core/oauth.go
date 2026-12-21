package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"mail2one/internal/platform/oauth"
	"mail2one/internal/platform/secrets"
	"mail2one/internal/store"
)

// OAuthProviderView провайдер, доступный в интерфейсе.
type OAuthProviderView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// OAuthCatalogView провайдер в каталоге для формы добавления: встроенные
// пресеты и записи файла, в том числе ещё не настроенные. Секрет клиента
// сюда не попадает; ClientID нужен, чтобы форма показала текущий ключ.
type OAuthCatalogView struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Configured      bool              `json:"configured"`
	HasSecret       bool              `json:"has_secret"`
	ClientID        string            `json:"client_id"`
	AuthURL         string            `json:"auth_url"`
	TokenURL        string            `json:"token_url"`
	UserInfoURL     string            `json:"userinfo_url"`
	Scopes          []string          `json:"scopes"`
	EmailFields     []string          `json:"email_fields"`
	IMAPHost        string            `json:"imap_host"`
	IMAPPort        int               `json:"imap_port"`
	IMAPSecurity    string            `json:"imap_security"`
	SMTPHost        string            `json:"smtp_host"`
	SMTPPort        int               `json:"smtp_port"`
	SMTPSecurity    string            `json:"smtp_security"`
	TokenAuth       string            `json:"token_auth"`
	UserInfoMethod  string            `json:"userinfo_method"`
	ExtraAuthParams map[string]string `json:"extra_auth_params,omitempty"`
}

// OAuthProviderInput поля формы добавления/изменения поставщика. Пустые
// поля при сохранении не затирают уже заданные (кроме нового провайдера).
type OAuthProviderInput struct {
	Name            string
	ClientID        string
	ClientSecret    string
	AuthURL         string
	TokenURL        string
	UserInfoURL     string
	Scopes          []string
	EmailFields     []string
	IMAPHost        string
	IMAPPort        int
	IMAPSecurity    string
	SMTPHost        string
	SMTPPort        int
	SMTPSecurity    string
	TokenAuth       string
	UserInfoMethod  string
	ExtraAuthParams map[string]string
}

// OAuthCallbackResult итог успешного входа через OAuth.
type OAuthCallbackResult struct {
	AccountID int64  `json:"account_id"`
	Email     string `json:"email"`
	Provider  string `json:"provider"`
	Created   bool   `json:"created"`
}

var (
	ErrOAuthProvider      = errors.New("core: OAuth-провайдер не настроен")
	ErrOAuthState         = errors.New("core: OAuth-сессия устарела, начните вход заново")
	ErrOAuthEmailMismatch = errors.New("core: OAuth вернул другой адрес ящика")
	ErrOAuthNoRefresh     = errors.New("core: провайдер не выдал refresh_token")
	ErrOAuthConfig        = errors.New("core: не удалось сохранить OAuth-провайдера")
)

// OAuthProviders отдаёт настроенных OAuth-провайдеров.
func (s *Service) OAuthProviders() ([]OAuthProviderView, error) {
	providers, err := oauth.Load(s.cfg.DataDir)
	if err != nil {
		return nil, err
	}
	out := make([]OAuthProviderView, 0, len(providers))
	for _, p := range providers {
		out = append(out, OAuthProviderView{ID: p.ID, Name: p.Name})
	}
	return out, nil
}

// OAuthCatalog отдаёт всех известных провайдеров с признаком настройки.
func (s *Service) OAuthCatalog() ([]OAuthCatalogView, error) {
	all, err := oauth.All(s.cfg.DataDir)
	if err != nil {
		return nil, err
	}
	out := make([]OAuthCatalogView, 0, len(all))
	for _, p := range all {
		out = append(out, OAuthCatalogView{
			ID: p.ID, Name: p.Name, Configured: p.Configured(), HasSecret: p.ClientSecret != "",
			ClientID: p.ClientID, AuthURL: p.AuthURL, TokenURL: p.TokenURL, UserInfoURL: p.UserInfoURL,
			Scopes: p.Scopes, EmailFields: p.EmailFields,
			IMAPHost: p.IMAPHost, IMAPPort: p.IMAPPort, IMAPSecurity: p.IMAPSecurity,
			SMTPHost: p.SMTPHost, SMTPPort: p.SMTPPort, SMTPSecurity: p.SMTPSecurity,
			TokenAuth: p.TokenAuth, UserInfoMethod: p.UserInfoMethod, ExtraAuthParams: p.ExtraAuthParams,
		})
	}
	return out, nil
}

// SaveOAuthProvider сохраняет провайдера в data/oauth.json: ключи, адреса
// OAuth и почтовых серверов. Секрет не возвращается наружу.
func (s *Service) SaveOAuthProvider(ctx context.Context, id string, in OAuthProviderInput) error {
	if s.readOnly {
		return errors.New("core: OAuth недоступен в read-only процессе")
	}
	provider := oauth.Provider{
		ID: id, Name: in.Name, ClientID: in.ClientID, ClientSecret: in.ClientSecret,
		AuthURL: in.AuthURL, TokenURL: in.TokenURL, UserInfoURL: in.UserInfoURL,
		Scopes: in.Scopes, EmailFields: in.EmailFields,
		IMAPHost: in.IMAPHost, IMAPPort: in.IMAPPort, IMAPSecurity: in.IMAPSecurity,
		SMTPHost: in.SMTPHost, SMTPPort: in.SMTPPort, SMTPSecurity: in.SMTPSecurity,
		TokenAuth: in.TokenAuth, UserInfoMethod: in.UserInfoMethod, ExtraAuthParams: in.ExtraAuthParams,
	}
	if err := oauth.SaveProviderConfig(s.cfg.DataDir, provider); err != nil {
		return fmt.Errorf("%w: %v", ErrOAuthConfig, err)
	}
	return nil
}

// OAuthStart создаёт state+PKCE и возвращает ссылку на согласие провайдера.
// accountID > 0 означает переподключение существующего ящика.
func (s *Service) OAuthStart(ctx context.Context, providerID string, accountID int64, redirectBase string) (string, error) {
	if s.readOnly {
		return "", errors.New("core: OAuth недоступен в read-only процессе")
	}
	providers, err := oauth.Load(s.cfg.DataDir)
	if err != nil {
		return "", err
	}
	provider, ok := oauth.Find(providers, providerID)
	if !ok {
		return "", ErrOAuthProvider
	}
	if accountID > 0 {
		if _, err := s.st.GetAccount(ctx, accountID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return "", ErrNotFound
			}
			return "", err
		}
	}
	state, err := oauth.NewState()
	if err != nil {
		return "", err
	}
	verifier, err := oauth.NewVerifier()
	if err != nil {
		return "", err
	}
	redirectURI := strings.TrimRight(redirectBase, "/") + "/api/v1/oauth/callback"
	if err := s.st.SaveOAuthState(ctx, store.OAuthState{
		State: state, Provider: provider.ID, Verifier: verifier,
		RedirectURI: redirectURI, AccountID: accountID, CreatedAt: time.Now(),
	}); err != nil {
		return "", err
	}
	return oauth.AuthorizationURL(provider, redirectURI, state, verifier), nil
}

// OAuthCallback завершает вход: меняет код на токены, получает адрес ящика и
// создаёт (или переподключает) ящик. Токены хранятся зашифрованными.
func (s *Service) OAuthCallback(ctx context.Context, code, state string) (OAuthCallbackResult, error) {
	if s.readOnly {
		return OAuthCallbackResult{}, errors.New("core: OAuth недоступен в read-only процессе")
	}
	if strings.TrimSpace(code) == "" || strings.TrimSpace(state) == "" {
		return OAuthCallbackResult{}, ErrOAuthState
	}
	pending, err := s.st.ConsumeOAuthState(ctx, state)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return OAuthCallbackResult{}, ErrOAuthState
		}
		return OAuthCallbackResult{}, err
	}
	if pending.CreatedAt.IsZero() || time.Since(pending.CreatedAt) > oauth.StateTTL {
		return OAuthCallbackResult{}, ErrOAuthState
	}
	providers, err := oauth.Load(s.cfg.DataDir)
	if err != nil {
		return OAuthCallbackResult{}, err
	}
	provider, ok := oauth.Find(providers, pending.Provider)
	if !ok {
		return OAuthCallbackResult{}, ErrOAuthProvider
	}
	httpClient := &http.Client{Timeout: oauth.HTTPTimeout}
	token, err := provider.Exchange(ctx, httpClient, code, pending.Verifier, pending.RedirectURI)
	if err != nil {
		return OAuthCallbackResult{}, err
	}
	email, err := provider.UserEmail(ctx, httpClient, token.AccessToken)
	if err != nil {
		return OAuthCallbackResult{}, err
	}
	box, err := s.Box()
	if err != nil {
		return OAuthCallbackResult{}, err
	}

	accounts, err := s.st.ListAccounts(ctx)
	if err != nil {
		return OAuthCallbackResult{}, err
	}
	var target *store.Account
	if pending.AccountID > 0 {
		for i := range accounts {
			if accounts[i].ID == pending.AccountID {
				target = &accounts[i]
				break
			}
		}
		if target == nil {
			return OAuthCallbackResult{}, ErrNotFound
		}
		if !strings.EqualFold(target.Email, email) {
			return OAuthCallbackResult{}, fmt.Errorf("%w: ожидался %s, получен %s", ErrOAuthEmailMismatch, target.Email, email)
		}
	} else {
		for i := range accounts {
			if strings.EqualFold(accounts[i].Email, email) {
				target = &accounts[i]
				break
			}
		}
	}
	created := target == nil
	existingRefresh := ""
	if target != nil {
		if old, oerr := s.st.GetAccountOAuth(ctx, target.ID); oerr == nil {
			existingRefresh, _ = box.Decrypt(old.RefreshToken)
		}
	}
	refresh := token.RefreshToken
	if refresh == "" {
		refresh = existingRefresh
	}
	if refresh == "" {
		return OAuthCallbackResult{}, ErrOAuthNoRefresh
	}
	encAccess, err := box.Encrypt(token.AccessToken)
	if err != nil {
		return OAuthCallbackResult{}, err
	}
	encRefresh, err := box.Encrypt(refresh)
	if err != nil {
		return OAuthCallbackResult{}, err
	}
	oauthRow := store.AccountOAuth{
		Provider: provider.ID, RefreshToken: encRefresh, AccessToken: encAccess, ExpiresAt: token.ExpiresAt,
	}

	var accountID int64
	err = s.st.WithTx(ctx, func(tx context.Context) error {
		if target == nil {
			color := accountPalette[len(accounts)%len(accountPalette)]
			id, ierr := s.st.InsertAccount(tx, store.Account{
				Email: email, Name: provider.Name, Color: color, Enabled: true, AllowExternalImages: true,
				IMAPHost: provider.IMAPHost, IMAPPort: provider.IMAPPort, IMAPSecurity: provider.IMAPSecurity,
				IMAPUser: email, IMAPSecret: "",
				SMTPHost: provider.SMTPHost, SMTPPort: provider.SMTPPort, SMTPSecurity: provider.SMTPSecurity,
				SMTPUser: email, SMTPSecret: "",
			})
			if ierr != nil {
				return ierr
			}
			accountID = id
		} else {
			accountID = target.ID
			updated := *target
			updated.IMAPHost, updated.IMAPPort, updated.IMAPSecurity, updated.IMAPUser, updated.IMAPSecret = provider.IMAPHost, provider.IMAPPort, provider.IMAPSecurity, email, ""
			updated.SMTPHost, updated.SMTPPort, updated.SMTPSecurity, updated.SMTPUser, updated.SMTPSecret = provider.SMTPHost, provider.SMTPPort, provider.SMTPSecurity, email, ""
			if uerr := s.st.UpdateAccountSettings(tx, updated); uerr != nil {
				return uerr
			}
		}
		oauthRow.AccountID = accountID
		if err := s.st.UpsertAccountOAuth(tx, oauthRow); err != nil {
			return err
		}
		message := "Подключён ящик " + email + " через OAuth (" + provider.Name + ")"
		if !created {
			message = "OAuth-доступ ящика " + email + " обновлён (" + provider.Name + ")"
		}
		if err := s.addJournal(tx, journalSystemKind, accountID, message, ""); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
	if err != nil {
		return OAuthCallbackResult{}, err
	}
	s.TriggerSync()
	return OAuthCallbackResult{AccountID: accountID, Email: email, Provider: provider.ID, Created: created}, nil
}

// oauthAccessToken возвращает живой access token, обновляя его при истечении.
func (s *Service) oauthAccessToken(ctx context.Context, box *secrets.Box, a store.Account, row store.AccountOAuth, provider oauth.Provider) (string, error) {
	access, err := box.Decrypt(row.AccessToken)
	if err != nil {
		return "", fmt.Errorf("core: OAuth access token %s: %w", a.Email, err)
	}
	refresh, err := box.Decrypt(row.RefreshToken)
	if err != nil {
		return "", fmt.Errorf("core: OAuth refresh token %s: %w", a.Email, err)
	}
	if access != "" && row.ExpiresAt.After(time.Now().Add(2*time.Minute)) {
		return access, nil
	}
	if refresh == "" {
		return "", fmt.Errorf("core: OAuth-токен %s истёк, переподключите ящик", a.Email)
	}
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	// Пока ждали lock, другой запрос мог уже обновить токен.
	if latest, lerr := s.st.GetAccountOAuth(ctx, a.ID); lerr == nil {
		if latestAccess, derr := box.Decrypt(latest.AccessToken); derr == nil &&
			latestAccess != "" && latest.ExpiresAt.After(time.Now().Add(2*time.Minute)) {
			return latestAccess, nil
		}
		if latestRefresh, derr := box.Decrypt(latest.RefreshToken); derr == nil && latestRefresh != "" {
			refresh = latestRefresh
		}
	}
	token, err := provider.Refresh(ctx, &http.Client{Timeout: oauth.HTTPTimeout}, refresh)
	if err != nil {
		return "", fmt.Errorf("core: не удалось обновить OAuth-токен %s: %w", a.Email, err)
	}
	if token.RefreshToken == "" {
		token.RefreshToken = refresh
	}
	encAccess, err := box.Encrypt(token.AccessToken)
	if err != nil {
		return "", err
	}
	encRefresh, err := box.Encrypt(token.RefreshToken)
	if err != nil {
		return "", err
	}
	if err := s.st.UpsertAccountOAuth(ctx, store.AccountOAuth{
		AccountID: a.ID, Provider: provider.ID, RefreshToken: encRefresh, AccessToken: encAccess, ExpiresAt: token.ExpiresAt,
	}); err != nil {
		return "", err
	}
	return token.AccessToken, nil
}
