package core

import (
	"context"
	"fmt"
	"strings"
	"time"

	"mail2one/internal/platform/secrets"
	"mail2one/internal/security"
)

const (
	metaAuthCheck     = "auth_check"
	metaAuthLogin     = "auth_login"
	defaultLogin      = "admin"
	sessionLifetime   = 7 * 24 * time.Hour
	journalAuthKind   = "auth"
	journalSyncKind   = "sync"
	journalSendKind   = "send"
	journalSystemKind = "system"
)

// setPasswordLocked записывает проверочный блок и запоминает ключ.
// Вызывается только из setup или после проверки старого пароля.
func (s *Service) setPasswordLocked(ctx context.Context, password string) error {
	box, err := secrets.NewBox(secrets.DeriveKey(password))
	if err != nil {
		return err
	}
	check, err := box.Encrypt(security.PasswordCheckValue)
	if err != nil {
		return err
	}
	if err := s.st.SetMeta(ctx, metaAuthCheck, check); err != nil {
		return err
	}
	s.keyMu.Lock()
	s.key = secrets.DeriveKey(password)
	s.keyMu.Unlock()
	return nil
}

// SetInitialPassword задаёт пароль на чистой базе. Повторно не разрешает.
func (s *Service) SetInitialPassword(ctx context.Context, password string) error {
	has, err := s.HasPassword(ctx)
	if err != nil {
		return err
	}
	if has {
		return ErrHasPassword
	}
	if password == "" {
		// Пустой пароль означает работу без входа: ключ "mail2one_".
		s.keyMu.Lock()
		s.key = secrets.DeriveKey("")
		s.keyMu.Unlock()
		return nil
	}
	return s.setPasswordLocked(ctx, password)
}

// verifyPassword проверяет пароль по сохранённому блоку.
func (s *Service) verifyPassword(ctx context.Context, password string) error {
	check, ok, err := s.st.GetMeta(ctx, metaAuthCheck)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoPassword
	}
	box, err := secrets.NewBox(secrets.DeriveKey(password))
	if err != nil {
		return err
	}
	plain, err := box.Decrypt(check)
	if err != nil || plain != security.PasswordCheckValue {
		return ErrWrongPassword
	}
	return nil
}

// normalizeLogin проверяет логин: латиница, цифры, точка, дефис, подчёркивание.
func normalizeLogin(raw string) (string, error) {
	login := strings.TrimSpace(raw)
	if login == "" || len([]rune(login)) > 32 {
		return "", ErrInvalidLogin
	}
	for _, r := range login {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-'
		if !ok {
			return "", ErrInvalidLogin
		}
	}
	return login, nil
}

// LoginName отдаёт логин для входа. По умолчанию admin.
func (s *Service) LoginName(ctx context.Context) (string, error) {
	raw, ok, err := s.st.GetMeta(ctx, metaAuthLogin)
	if err != nil {
		return "", err
	}
	login := strings.TrimSpace(raw)
	if !ok || login == "" {
		return defaultLogin, nil
	}
	return login, nil
}

// SetLoginName меняет логин для входа.
func (s *Service) SetLoginName(ctx context.Context, raw string) (string, error) {
	login, err := normalizeLogin(raw)
	if err != nil {
		return "", err
	}
	if err := s.st.SetMeta(ctx, metaAuthLogin, login); err != nil {
		return "", err
	}
	_ = s.addJournal(ctx, journalAuthKind, 0, "Изменён логин", login)
	return login, nil
}

// Login проверяет логин и мастер-пароль и выдаёт сессию.
func (s *Service) Login(ctx context.Context, login, password string) (SessionInfo, error) {
	stored, err := s.LoginName(ctx)
	if err != nil {
		return SessionInfo{}, err
	}
	if !strings.EqualFold(strings.TrimSpace(login), stored) {
		return SessionInfo{}, ErrWrongPassword
	}
	if err := s.verifyPassword(ctx, password); err != nil {
		return SessionInfo{}, err
	}
	s.keyMu.Lock()
	s.key = secrets.DeriveKey(password)
	s.keyMu.Unlock()

	session, err := s.newSession(ctx)
	if err != nil {
		return SessionInfo{}, err
	}
	_ = s.addJournal(ctx, journalAuthKind, 0, "Вход в хаб", login)
	// После входа подтягиваем свежие письма в фоне.
	go s.runSync(context.Background())
	return session, nil
}

// OpenSession выдаёт сессию, когда пароль не задан. Нужна для CSRF-токена
// в режиме без входа.
func (s *Service) OpenSession(ctx context.Context) (SessionInfo, error) {
	has, err := s.HasPassword(ctx)
	if err != nil {
		return SessionInfo{}, err
	}
	if has {
		return SessionInfo{}, ErrLocked
	}
	if s.Locked() {
		return SessionInfo{}, ErrLocked
	}
	return s.newSession(ctx)
}

// newSession выдаёт новую сессию и CSRF-токен.
func (s *Service) newSession(ctx context.Context) (SessionInfo, error) {
	token, err := security.RandomToken(32)
	if err != nil {
		return SessionInfo{}, err
	}
	csrf, err := security.RandomToken(24)
	if err != nil {
		return SessionInfo{}, err
	}
	expires := time.Now().Add(sessionLifetime)
	if err := s.st.CreateSession(ctx, security.HashToken(token), csrf, expires); err != nil {
		return SessionInfo{}, err
	}
	return SessionInfo{Token: token, CSRF: csrf, ExpiresAt: expires}, nil
}

// Authenticate проверяет токен сессии и отдаёт CSRF-токен.
func (s *Service) Authenticate(ctx context.Context, token string) (string, bool, error) {
	if token == "" {
		return "", false, nil
	}
	has, err := s.HasPassword(ctx)
	if err != nil {
		return "", false, err
	}
	csrf, expires, ok, err := s.st.GetSession(ctx, security.HashToken(token))
	if err != nil || !ok {
		return "", false, err
	}
	if time.Now().After(expires) {
		_ = s.st.DeleteSession(ctx, security.HashToken(token))
		return "", false, nil
	}
	if has && s.Locked() {
		return "", false, nil
	}
	return csrf, true, nil
}

// Logout удаляет сессию.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	_ = s.addJournal(ctx, journalAuthKind, 0, "Выход из хаба", "")
	return s.st.DeleteSession(ctx, security.HashToken(token))
}

// ChangePassword меняет мастер-пароль, перешифровывает секреты ящиков
// и выдаёт новую сессию.
func (s *Service) ChangePassword(ctx context.Context, current, next string) (SessionInfo, error) {
	has, err := s.HasPassword(ctx)
	if err != nil {
		return SessionInfo{}, err
	}
	if has {
		if err := s.verifyPassword(ctx, current); err != nil {
			return SessionInfo{}, err
		}
	}
	oldBox, err := s.Box()
	if err != nil {
		return SessionInfo{}, err
	}

	var newBox *secrets.Box
	if next == "" {
		newBox, err = secrets.NewBox(secrets.DeriveKey(""))
	} else {
		newBox, err = secrets.NewBox(secrets.DeriveKey(next))
	}
	if err != nil {
		return SessionInfo{}, err
	}

	accounts, err := s.st.ListAccounts(ctx)
	if err != nil {
		return SessionInfo{}, err
	}
	for _, a := range accounts {
		imapPlain, err := oldBox.Decrypt(a.IMAPSecret)
		if err != nil {
			return SessionInfo{}, fmt.Errorf("core: расшифровка секрета %s: %w", a.Email, err)
		}
		smtpPlain, err := oldBox.Decrypt(a.SMTPSecret)
		if err != nil {
			return SessionInfo{}, fmt.Errorf("core: расшифровка секрета %s: %w", a.Email, err)
		}
		imapEnc, err := newBox.Encrypt(imapPlain)
		if err != nil {
			return SessionInfo{}, err
		}
		smtpEnc, err := newBox.Encrypt(smtpPlain)
		if err != nil {
			return SessionInfo{}, err
		}
		if err := s.st.UpdateAccountSecrets(ctx, a.ID, imapEnc, smtpEnc); err != nil {
			return SessionInfo{}, err
		}
	}

	if next == "" {
		if err := s.st.DeleteMeta(ctx, metaAuthCheck); err != nil {
			return SessionInfo{}, err
		}
		s.keyMu.Lock()
		s.key = secrets.DeriveKey("")
		s.keyMu.Unlock()
	} else {
		if err := s.setPasswordLocked(ctx, next); err != nil {
			return SessionInfo{}, err
		}
	}
	if err := s.st.DeleteAllSessions(ctx); err != nil {
		return SessionInfo{}, err
	}
	_ = s.addJournal(ctx, journalAuthKind, 0, "Смена мастер-пароля", "")
	if next == "" {
		return s.newSession(ctx)
	}
	login, err := s.LoginName(ctx)
	if err != nil {
		return SessionInfo{}, err
	}
	return s.Login(ctx, login, next)
}
