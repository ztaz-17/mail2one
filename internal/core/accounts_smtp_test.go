package core

import (
	"context"
	"errors"
	"strings"
	"testing"

	"mail2one/internal/contracts"
)

type fakeCheckSender struct {
	checkErr error
	checks   int
	last     contracts.ServerConfig
}

func (f *fakeCheckSender) Send(_ context.Context, _ contracts.ServerConfig, _ string, _ []string, _ []byte) error {
	return nil
}

func (f *fakeCheckSender) Check(_ context.Context, server contracts.ServerConfig) error {
	f.checks++
	f.last = server
	return f.checkErr
}

type fakeAccountSession struct {
	fakeDeleteSession
}

// ListFolders возвращает ошибку: фоновый синк после сохранения ящика не
// должен ронять тест и лезть в сеть.
func (fakeAccountSession) ListFolders(context.Context) ([]contracts.FolderInfo, error) {
	return nil, errors.New("sync skipped in test")
}

type fakeAccountDialer struct {
	session *fakeAccountSession
}

func (d fakeAccountDialer) Open(context.Context, contracts.AccountConfig) (MailSession, error) {
	return d.session, nil
}

func smtpAccountInput(email string) AccountInput {
	return AccountInput{
		Email: email, Name: "Новый ящик",
		IMAP: contracts.ServerConfig{Host: "imap.example.org", Port: 993, Security: "ssl", User: email, Secret: "pass"},
		SMTP: contracts.ServerConfig{Host: "smtp.example.org", Port: 465, Security: "ssl", User: email, Secret: "pass"},
	}
}

// TestAddAccountChecksSMTP: при подключении ящика проверяются и IMAP, и SMTP;
// при ошибке SMTP ящик не сохраняется и возвращается account.invalid.
func TestAddAccountChecksSMTP(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newLocalLabelService(t)
	svc.dialer = fakeAccountDialer{session: &fakeAccountSession{}}
	sender := &fakeCheckSender{checkErr: errors.New("535 auth failed")}
	svc.sender = sender
	before, err := svc.st.ListAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.AddAccount(ctx, smtpAccountInput("new@example.org"))
	if !errors.Is(err, ErrAccountInvalid) || !strings.Contains(err.Error(), "проверка SMTP") {
		t.Fatalf("ожидалась ошибка проверки SMTP, получили %v", err)
	}
	if sender.checks != 1 || sender.last.Host != "smtp.example.org" {
		t.Fatalf("SMTP-проверка не вызвана: checks=%d host=%q", sender.checks, sender.last.Host)
	}
	after, err := svc.st.ListAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("ящик сохранился при ошибке SMTP: было %d, стало %d", len(before), len(after))
	}

	sender.checkErr = nil
	if _, err := svc.AddAccount(ctx, smtpAccountInput("new@example.org")); err != nil {
		t.Fatalf("подключение с рабочим SMTP: %v", err)
	}
	if sender.checks != 2 {
		t.Fatalf("ожидалось 2 проверки SMTP, получили %d", sender.checks)
	}
}

// TestUpdateAccountSettingsChecksSMTP: правка SMTP-сервера проверяет SMTP;
// при ошибке старые настройки остаются.
func TestUpdateAccountSettingsChecksSMTP(t *testing.T) {
	ctx := context.Background()
	svc, accountID, _ := newLocalLabelService(t)
	svc.dialer = fakeAccountDialer{session: &fakeAccountSession{}}
	sender := &fakeCheckSender{checkErr: errors.New("535 auth failed")}
	svc.sender = sender

	_, err := svc.UpdateAccountSettings(ctx, accountID, AccountSettingsInput{
		SMTP: contracts.ServerConfig{Host: "smtp.new.example.org", Port: 587, Security: "starttls"},
	})
	if !errors.Is(err, ErrAccountInvalid) || !strings.Contains(err.Error(), "проверка SMTP") {
		t.Fatalf("ожидалась ошибка проверки SMTP, получили %v", err)
	}
	if sender.checks != 1 || sender.last.Host != "smtp.new.example.org" || sender.last.Port != 587 {
		t.Fatalf("SMTP-проверка не вызвана или неверные параметры: %+v", sender.last)
	}
	account, err := svc.st.GetAccount(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if account.SMTPHost == "smtp.new.example.org" {
		t.Fatal("настройки сохранились при ошибке SMTP")
	}

	sender.checkErr = nil
	if _, err := svc.UpdateAccountSettings(ctx, accountID, AccountSettingsInput{
		SMTP: contracts.ServerConfig{Host: "smtp.new.example.org", Port: 587, Security: "starttls"},
	}); err != nil {
		t.Fatalf("сохранение с рабочим SMTP: %v", err)
	}
	account, err = svc.st.GetAccount(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if account.SMTPHost != "smtp.new.example.org" || account.SMTPPort != 587 || account.SMTPSecurity != "starttls" {
		t.Fatalf("SMTP-настройки не сохранились: %+v", account)
	}
}

// TestTestAccountChecksSMTP: кнопка «Проверить» проверяет оба протокола.
func TestTestAccountChecksSMTP(t *testing.T) {
	ctx := context.Background()
	svc, accountID, _ := newLocalLabelService(t)
	svc.dialer = fakeAccountDialer{session: &fakeAccountSession{}}
	sender := &fakeCheckSender{checkErr: errors.New("535 auth failed")}
	svc.sender = sender
	err := svc.TestAccount(ctx, accountID)
	if !errors.Is(err, ErrAccountInvalid) || !strings.Contains(err.Error(), "проверка SMTP") {
		t.Fatalf("ожидалась ошибка проверки SMTP, получили %v", err)
	}
	if sender.checks != 1 {
		t.Fatalf("SMTP-проверка не вызвана: checks=%d", sender.checks)
	}
	sender.checkErr = nil
	if err := svc.TestAccount(ctx, accountID); err != nil {
		t.Fatalf("проверка с рабочим SMTP: %v", err)
	}
	if sender.checks != 2 {
		t.Fatalf("ожидалось 2 проверки SMTP, получили %d", sender.checks)
	}
}

// TestMultipleAccountsSameProvider: два ящика одного провайдера, переименование
// и отключение работают независимо; одинаковый адрес повторно не заводится.
func TestMultipleAccountsSameProvider(t *testing.T) {
	ctx := context.Background()
	svc, firstID, _ := newLocalLabelService(t)
	svc.dialer = fakeAccountDialer{session: &fakeAccountSession{}}
	svc.sender = &fakeCheckSender{}

	second, err := svc.AddAccount(ctx, smtpAccountInput("second@mail.ru"))
	if err != nil {
		t.Fatalf("второй ящик того же провайдера: %v", err)
	}
	if second.ID == firstID || !second.Enabled {
		t.Fatalf("неверный второй ящик: %+v", second)
	}
	if _, err := svc.AddAccount(ctx, smtpAccountInput("second@mail.ru")); !errors.Is(err, ErrAccountExists) {
		t.Fatalf("повторный адрес должен отклоняться: %v", err)
	}

	disabled := false
	updated, err := svc.UpdateAccount(ctx, second.ID, "Второй ящик", "#ff8800", &disabled, nil)
	if err != nil {
		t.Fatalf("переименование и отключение: %v", err)
	}
	if updated.Name != "Второй ящик" || updated.Enabled {
		t.Fatalf("изменения не применились: %+v", updated)
	}
	stored, err := svc.st.GetAccount(ctx, second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Name != "Второй ящик" || stored.Enabled || stored.Email != "second@mail.ru" {
		t.Fatalf("в базе неверные данные: %+v", stored)
	}
	first, err := svc.st.GetAccount(ctx, firstID)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Enabled || first.Name == "Второй ящик" {
		t.Fatalf("первый ящик затронут: %+v", first)
	}
}
