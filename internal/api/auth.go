package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"mail2one/internal/core"
	"mail2one/internal/security"
)

const (
	sessionCookie = "mail2one_session"
	ctxAuthKey    = "auth"
	maxJSONBody   = 1 << 20
)

type authCtx struct {
	Token string
	CSRF  string
}

// authRequired middleware проверяет сессию и CSRF для изменяющих запросов.
func (s *Server) authRequired(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || cookie.Value == "" {
			writeError(w, http.StatusUnauthorized, "auth.required", "нужен вход")
			return
		}
		csrf, ok, err := s.core.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			s.fail(w, err)
			return
		}
		if !ok {
			s.clearSessionCookie(w)
			writeError(w, http.StatusUnauthorized, "auth.required", "нужен вход")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !csrfEqual(r.Header.Get("X-CSRF-Token"), csrf) {
				writeError(w, http.StatusForbidden, "csrf.invalid", "неверный CSRF-токен")
				return
			}
		}
		ctx := context.WithValue(r.Context(), ctxAuthKey, authCtx{Token: cookie.Value, CSRF: csrf})
		next(w, r.WithContext(ctx))
	}
}

func csrfEqual(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return security.Equal(a, b)
}

// sessionResponse состояние входа для фронтенда.
type sessionResponse struct {
	Authenticated bool   `json:"authenticated"`
	HasPassword   bool   `json:"has_password"`
	Locked        bool   `json:"locked"`
	CSRF          string `json:"csrf,omitempty"`
	BasePath      string `json:"base_path"`
	SyncEvery     string `json:"sync_every"`
}

// handleSession отдаёт состояние входа.
func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) error {
	has, err := s.core.HasPassword(r.Context())
	if err != nil {
		return err
	}
	resp := sessionResponse{
		HasPassword: has, Locked: s.core.Locked(),
		BasePath: s.cfg.BasePath, SyncEvery: s.cfg.SyncEvery.String(),
	}
	if cookie, cerr := r.Cookie(sessionCookie); cerr == nil && cookie.Value != "" {
		if csrf, ok, aerr := s.core.Authenticate(r.Context(), cookie.Value); aerr == nil && ok {
			resp.Authenticated = true
			resp.CSRF = csrf
		}
	}
	// Пароль не задан: вход не нужен, но сессия нужна для CSRF-токена.
	if !resp.Authenticated && !has {
		session, err := s.core.OpenSession(r.Context())
		if err != nil {
			return err
		}
		s.setSessionCookie(w, session)
		resp.Authenticated = true
		resp.CSRF = session.CSRF
	}
	writeJSON(w, http.StatusOK, resp)
	return nil
}

type passwordRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

// handleLogin проверяет логин и пароль и ставит cookie сессии.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) error {
	var req passwordRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	session, err := s.core.Login(r.Context(), req.Login, req.Password)
	if err != nil {
		return err
	}
	s.setSessionCookie(w, session)
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"csrf":          session.CSRF,
	})
	return nil
}

// handleLogout удаляет сессию.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) error {
	auth, _ := r.Context().Value(ctxAuthKey).(authCtx)
	if err := s.core.Logout(r.Context(), auth.Token); err != nil {
		return err
	}
	s.clearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

type loginInfoResponse struct {
	Login string `json:"login"`
}

type saveLoginRequest struct {
	Login string `json:"login"`
}

// handleLoginInfo отдаёт логин для входа.
func (s *Server) handleLoginInfo(w http.ResponseWriter, r *http.Request) error {
	login, err := s.core.LoginName(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, loginInfoResponse{Login: login})
	return nil
}

// handleSaveLogin меняет логин для входа.
func (s *Server) handleSaveLogin(w http.ResponseWriter, r *http.Request) error {
	var req saveLoginRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	login, err := s.core.SetLoginName(r.Context(), req.Login)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, loginInfoResponse{Login: login})
	return nil
}

type changePasswordRequest struct {
	Current string `json:"current"`
	Next    string `json:"next"`
}

// handleChangePassword меняет мастер-пароль и выдаёт новую сессию.
func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) error {
	var req changePasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	session, err := s.core.ChangePassword(r.Context(), req.Current, req.Next)
	if err != nil {
		return err
	}
	s.setSessionCookie(w, session)
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"csrf":          session.CSRF,
		"has_password":  req.Next != "",
	})
	return nil
}

func (s *Server) setSessionCookie(w http.ResponseWriter, session core.SessionInfo) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    session.Token,
		Path:     s.cfg.BasePath,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		Expires:  session.ExpiresAt,
		MaxAge:   int(time.Until(session.ExpiresAt).Seconds()),
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     s.cfg.BasePath,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// decodeJSON читает тело запроса с ограничением размера.
func decodeJSON(r *http.Request, out any) error {
	return decodeJSONLimit(r, out, maxJSONBody)
}

// decodeJSONLimit нужен внутреннему API sync: пачка писем с телами больше
// лимита публичных запросов.
func decodeJSONLimit(r *http.Request, out any, limit int64) error {
	defer r.Body.Close()
	limited := io.LimitReader(r.Body, limit)
	dec := json.NewDecoder(limited)
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return badRequest(fmt.Sprintf("не разобрал JSON: %v", err))
	}
	return nil
}
