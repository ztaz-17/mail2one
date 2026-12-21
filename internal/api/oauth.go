package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"mail2one/internal/core"
)

// publicBaseURL внешний адрес приложения для OAuth redirect_uri. Если
// MAIL2ONE_PUBLIC_URL не задан, собираем из заголовков web/nginx.
func (s *Server) publicBaseURL(r *http.Request) string {
	if s.cfg.PublicURL != "" {
		return strings.TrimRight(s.cfg.PublicURL, "/")
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if proto == "" {
		proto = "http"
		if r.TLS != nil {
			proto = "https"
		}
	}
	host := r.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = r.Host
	}
	return strings.TrimRight(proto+"://"+host+s.cfg.BasePath, "/")
}

func (s *Server) handleOAuthProviders(w http.ResponseWriter, r *http.Request) error {
	providers, err := s.core.OAuthProviders()
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"providers": providers})
	return nil
}

type oauthSaveRequest struct {
	Name            string            `json:"name"`
	ClientID        string            `json:"client_id"`
	ClientSecret    string            `json:"client_secret"`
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
	ExtraAuthParams map[string]string `json:"extra_auth_params"`
}

// handleOAuthCatalog отдаёт всех известных провайдеров (включая ещё не
// настроенные) и точный redirect_uri для формы добавления поставщика.
func (s *Server) handleOAuthCatalog(w http.ResponseWriter, r *http.Request) error {
	providers, err := s.core.OAuthCatalog()
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"providers":    providers,
		"redirect_uri": s.publicBaseURL(r) + "/api/v1/oauth/callback",
	})
	return nil
}

// handleOAuthSaveProvider сохраняет client_id/client_secret в data/oauth.json.
// Секрет обратно не возвращается; форма после сохранения перечитывает список.
func (s *Server) handleOAuthSaveProvider(w http.ResponseWriter, r *http.Request) error {
	var req oauthSaveRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	err := s.core.SaveOAuthProvider(r.Context(), r.PathValue("id"), core.OAuthProviderInput{
		Name: req.Name, ClientID: req.ClientID, ClientSecret: req.ClientSecret,
		AuthURL: req.AuthURL, TokenURL: req.TokenURL, UserInfoURL: req.UserInfoURL,
		Scopes: req.Scopes, EmailFields: req.EmailFields,
		IMAPHost: req.IMAPHost, IMAPPort: req.IMAPPort, IMAPSecurity: req.IMAPSecurity,
		SMTPHost: req.SMTPHost, SMTPPort: req.SMTPPort, SMTPSecurity: req.SMTPSecurity,
		TokenAuth: req.TokenAuth, UserInfoMethod: req.UserInfoMethod, ExtraAuthParams: req.ExtraAuthParams,
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

type oauthStartRequest struct {
	Provider  string `json:"provider"`
	AccountID int64  `json:"account_id,omitempty"`
}

func (s *Server) handleOAuthStart(w http.ResponseWriter, r *http.Request) error {
	var req oauthStartRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	authURL, err := s.core.OAuthStart(r.Context(), req.Provider, req.AccountID, s.publicBaseURL(r))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": authURL})
	return nil
}

// handleOAuthCallback принимает redirect от провайдера и возвращает браузер
// в настройки ящиков с результатом. Ошибки не отдаём как JSON: пользователь
// в этот момент в браузере, поэтому короткая причина уходит в query.
func (s *Server) handleOAuthCallback(w http.ResponseWriter, r *http.Request) error {
	query := r.URL.Query()
	result, err := s.core.OAuthCallback(r.Context(), query.Get("code"), query.Get("state"))
	base := s.publicBaseURL(r) + "/?"
	if err != nil {
		s.logger.Warn("oauth callback", "error", err)
		message := "не удалось подключить ящик"
		switch {
		case errors.Is(err, core.ErrOAuthProvider):
			message = "OAuth-провайдер не настроен"
		case errors.Is(err, core.ErrOAuthState):
			message = "сессия входа устарела, попробуйте ещё раз"
		case errors.Is(err, core.ErrOAuthEmailMismatch):
			message = "провайдер вернул другой адрес ящика"
		case errors.Is(err, core.ErrOAuthNoRefresh):
			message = "провайдер не выдал доступ для продления входа"
		default:
			if msg := strings.TrimSpace(err.Error()); msg != "" && len(msg) <= 160 {
				message = msg
			}
		}
		http.Redirect(w, r, base+"settings=accounts&oauth_error="+url.QueryEscape(message), http.StatusFound)
		return nil
	}
	values := url.Values{}
	values.Set("settings", "accounts")
	values.Set("oauth", "ok")
	values.Set("provider", result.Provider)
	http.Redirect(w, r, base+values.Encode(), http.StatusFound)
	return nil
}
