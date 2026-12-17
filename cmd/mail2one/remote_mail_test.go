package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"mail2one/internal/contracts"
)

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestRemoteMailAdapters(t *testing.T) {
	var mu sync.Mutex
	var ops []contracts.MailOpRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var op contracts.MailOpRequest
		if err := json.NewDecoder(r.Body).Decode(&op); err != nil {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		mu.Lock()
		ops = append(ops, op)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch op.Op {
		case contracts.MailOpListFolders:
			_ = json.NewEncoder(w).Encode(contracts.MailOpResponse{Folders: []contracts.FolderInfo{{Name: "INBOX", Role: "inbox"}}})
		case contracts.MailOpAppend:
			_ = json.NewEncoder(w).Encode(contracts.MailOpResponse{})
		case contracts.MailOpSetKeywordsByMessageID:
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "keywords не поддерживаются", "kind": "keywords_unsupported"})
		case contracts.MailOpSMTPSend:
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "smtp: 550 rejected"})
		default:
			_ = json.NewEncoder(w).Encode(contracts.MailOpResponse{})
		}
	}))
	defer srv.Close()

	client := newRemoteMailClient(srv.URL, testLogger())
	dialer := &remoteDialer{c: client}
	cfg := contracts.AccountConfig{Email: "new@example.org", IMAP: contracts.ServerConfig{Host: "imap.example.org", User: "new@example.org", Secret: "secret"}}

	// Проверка нового ящика (его ещё нет в БД) передаёт настройки целиком.
	if err := dialer.Check(context.Background(), cfg); err != nil {
		t.Fatalf("Check: %v", err)
	}
	session, err := dialer.Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	folders, err := session.ListFolders(context.Background())
	if err != nil || len(folders) != 1 || folders[0].Name != "INBOX" {
		t.Fatalf("ListFolders: %+v, %v", folders, err)
	}
	if err := session.Append(context.Background(), "Drafts", []byte("raw"), []string{"\\Draft"}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	// Ошибка keywords мапится в общий sentinel, чтобы DeleteLabel понял.
	if err := session.SetKeywordsByMessageID(context.Background(), "INBOX", "<m@x>", nil, []string{"work"}); !errors.Is(err, contracts.ErrKeywordsUnsupported) {
		t.Fatalf("ожидался ErrKeywordsUnsupported: %v", err)
	}
	sender := &remoteSender{c: client}
	if err := sender.Send(context.Background(), contracts.ServerConfig{Host: "smtp.example.org"}, "me@example.org", []string{"you@example.org"}, []byte("raw mail")); err == nil || !strings.Contains(err.Error(), "550 rejected") {
		t.Fatalf("ошибка SMTP должна сохранить текст: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(ops) < 5 {
		t.Fatalf("операции не дошли до sync: %+v", ops)
	}
	if ops[0].Op != contracts.MailOpOpen || ops[0].Account.Email != "new@example.org" || ops[0].Account.IMAP.Secret != "secret" {
		t.Fatalf("проверка IMAP ушла без настроек: %+v", ops[0])
	}
	if ops[4].Op != contracts.MailOpSMTPSend || ops[4].SMTP.Host != "smtp.example.org" || string(ops[4].Raw) != "raw mail" {
		t.Fatalf("SMTP-запрос: %+v", ops[4])
	}
}
