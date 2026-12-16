package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/store"
)

type fakeLabelSession struct {
	MailSession
	setFlagsErr error
	setCalls    int
}

func (f *fakeLabelSession) SetFlags(_ context.Context, _ string, _ uint32, _, _ []string) error {
	f.setCalls++
	return f.setFlagsErr
}

func (f *fakeLabelSession) Close() error { return nil }

type fakeLabelDialer struct {
	session *fakeLabelSession
}

func (f fakeLabelDialer) Open(_ context.Context, _ contracts.AccountConfig) (MailSession, error) {
	return f.session, nil
}

func newLocalLabelService(t *testing.T) (*Service, int64, int64) {
	t.Helper()
	ctx := context.Background()
	svc := newAuthService(t)
	box, err := svc.Box()
	if err != nil {
		t.Fatal(err)
	}
	secret, err := box.Encrypt("password")
	if err != nil {
		t.Fatal(err)
	}
	accountID, err := svc.st.InsertAccount(ctx, store.Account{
		Email: "me@mail.ru", Name: "me", Color: "#188038", Enabled: true,
		IMAPHost: "imap.mail.ru", IMAPPort: 993, IMAPSecurity: "ssl", IMAPUser: "me@mail.ru", IMAPSecret: secret,
		SMTPHost: "smtp.mail.ru", SMTPPort: 465, SMTPSecurity: "ssl", SMTPUser: "me@mail.ru", SMTPSecret: secret,
	})
	if err != nil {
		t.Fatal(err)
	}
	folderID, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "INBOX", Role: "inbox", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	return svc, accountID, folderID
}

func TestLabelsFallbackLocalWhenKeywordsUnsupported(t *testing.T) {
	ctx := context.Background()
	svc, accountID, folderID := newLocalLabelService(t)
	messageID, err := svc.st.UpsertMessage(ctx, store.Message{
		AccountID: accountID, FolderID: folderID, UID: 1, Subject: "Письмо",
		FromAddr: "a@example.org", Date: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	label, err := svc.CreateLabel(ctx, "Важное", "vazhnoe", "pink")
	if err != nil {
		t.Fatal(err)
	}
	session := &fakeLabelSession{setFlagsErr: contracts.ErrKeywordsUnsupported}
	svc.dialer = fakeLabelDialer{session: session}

	if err := svc.AddMessageLabels(ctx, messageID, []int64{label.ID}); err != nil {
		t.Fatalf("метка должна сохраниться локально: %v", err)
	}
	labels, err := svc.st.MessageLabels(ctx, messageID)
	if err != nil || len(labels) != 1 || labels[0].Keyword != "vazhnoe" {
		t.Fatalf("локальные метки письма: %+v, %v", labels, err)
	}
	if !svc.labelsLocalOnly(ctx, accountID) {
		t.Fatal("ящик должен быть помечен как локальные метки")
	}

	// Синхронизация такого ящика не должна затирать локальные метки пустым
	// набором keywords с сервера.
	if err := svc.syncEnvelopeLabels(ctx, accountID, []pendingLabel{{id: messageID, keywords: nil}}, map[string]int64{}); err != nil {
		t.Fatal(err)
	}
	if labels, _ := svc.st.MessageLabels(ctx, messageID); len(labels) != 1 {
		t.Fatalf("синхронизация затёрла локальную метку: %+v", labels)
	}

	callsBefore := session.setCalls
	if err := svc.RemoveMessageLabels(ctx, messageID, []int64{label.ID}); err != nil {
		t.Fatalf("снятие локальной метки: %v", err)
	}
	if labels, _ := svc.st.MessageLabels(ctx, messageID); len(labels) != 0 {
		t.Fatalf("метка не снялась локально: %+v", labels)
	}
	if session.setCalls != callsBefore {
		t.Fatal("для локального ящика сервер не должен трогаться при снятии метки")
	}

	// Удаление самой метки тоже не должно падать на сервере без keywords.
	if err := svc.AddMessageLabels(ctx, messageID, []int64{label.ID}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteLabel(ctx, label.ID); err != nil {
		t.Fatalf("удаление локальной метки: %v", err)
	}
}

func TestLabelsReturnServerErrorForNetworkFailure(t *testing.T) {
	ctx := context.Background()
	svc, accountID, folderID := newLocalLabelService(t)
	messageID, err := svc.st.UpsertMessage(ctx, store.Message{
		AccountID: accountID, FolderID: folderID, UID: 1, Subject: "Письмо",
		FromAddr: "a@example.org", Date: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	label, err := svc.CreateLabel(ctx, "Работа", "work", "blue")
	if err != nil {
		t.Fatal(err)
	}
	session := &fakeLabelSession{setFlagsErr: errors.New("imap: connection reset")}
	svc.dialer = fakeLabelDialer{session: session}
	if err := svc.AddMessageLabels(ctx, messageID, []int64{label.ID}); err == nil {
		t.Fatal("сетевая ошибка не должна молча становиться локальной меткой")
	}
	if labels, _ := svc.st.MessageLabels(ctx, messageID); len(labels) != 0 {
		t.Fatalf("при сетевой ошибке метка не должна сохраняться: %+v", labels)
	}
}
