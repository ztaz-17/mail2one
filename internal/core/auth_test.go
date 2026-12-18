package core

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"mail2one/internal/platform/config"
	"mail2one/internal/store"
)

func newAuthService(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := New(st, config.Config{}, nil, nil, log)
	t.Cleanup(func() {
		svc.WaitBackground()
		_ = st.Close()
	})
	return svc
}

func TestLoginNameAndValidation(t *testing.T) {
	ctx := context.Background()
	svc := newAuthService(t)
	login, err := svc.LoginName(ctx)
	if err != nil || login != "admin" {
		t.Fatalf("логин по умолчанию: %q, %v", login, err)
	}
	saved, err := svc.SetLoginName(ctx, "  ztaz.17  ")
	if err != nil || saved != "ztaz.17" {
		t.Fatalf("сохранение логина: %q, %v", saved, err)
	}
	login, err = svc.LoginName(ctx)
	if err != nil || login != "ztaz.17" {
		t.Fatalf("логин после сохранения: %q, %v", login, err)
	}
	for _, bad := range []string{"", "   ", "два слова", "a b", "a/b", strings.Repeat("a", 33)} {
		if _, err := svc.SetLoginName(ctx, bad); !errors.Is(err, ErrInvalidLogin) {
			t.Errorf("логин %q: ожидалась ErrInvalidLogin, получили %v", bad, err)
		}
	}
}

func TestLoginChecksUsernameAndPassword(t *testing.T) {
	ctx := context.Background()
	svc := newAuthService(t)
	if err := svc.SetInitialPassword(ctx, "secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Login(ctx, "admin", "wrong"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("неверный пароль: %v", err)
	}
	if _, err := svc.Login(ctx, "other", "secret"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("неверный логин: %v", err)
	}
	session, err := svc.Login(ctx, " admin ", "secret")
	if err != nil || session.Token == "" || session.CSRF == "" {
		t.Fatalf("вход admin: %+v, %v", session, err)
	}
	if _, err := svc.SetLoginName(ctx, "operator"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Login(ctx, "admin", "secret"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("старый логин после смены: %v", err)
	}
	if _, err := svc.Login(ctx, "operator", "secret"); err != nil {
		t.Fatalf("новый логин: %v", err)
	}
	// Смена пароля переводит на новый пароль и сохраняет логин.
	if session, err := svc.ChangePassword(ctx, "secret", "newsecret"); err != nil || session.Token == "" {
		t.Fatalf("смена пароля: %+v, %v", session, err)
	}
	if _, err := svc.Login(ctx, "admin", "newsecret"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("вход admin после смены пароля: %v", err)
	}
	if _, err := svc.Login(ctx, "operator", "newsecret"); err != nil {
		t.Fatalf("вход с новым паролем: %v", err)
	}
}
