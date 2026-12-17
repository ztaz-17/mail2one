package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/store"
)

// TestSyncRPCLocalApply: sync-процесс присылает результаты IMAP, core
// применяет их к SQLite: заголовки, тела, удаление пропавших, счётчики.
func TestSyncRPCLocalApply(t *testing.T) {
	ctx := context.Background()
	svc, accountID, _ := newLocalLabelService(t)

	plan, err := svc.SyncPlan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Accounts) != 1 || plan.Accounts[0].Email != "me@mail.ru" {
		t.Fatalf("план: %+v", plan)
	}
	if plan.Accounts[0].Config.IMAP.Host != "imap.mail.ru" {
		t.Fatalf("в плане нет расшифрованных настроек: %+v", plan.Accounts[0].Config)
	}
	if len(plan.Accounts[0].Folders) != 1 || plan.Accounts[0].Folders[0].Name != "INBOX" {
		t.Fatalf("папки в плане: %+v", plan.Accounts[0].Folders)
	}

	folder := contracts.FolderInfo{Name: "INBOX", Role: "inbox", Delimiter: '/'}
	envelope := func(uid uint32, seen bool, subject string) contracts.Envelope {
		flags := []string{"\\Seen"}
		if !seen {
			flags = nil
		}
		return contracts.Envelope{
			UID: uid, Flags: flags, Subject: subject, FromAddr: "a@example.org",
			MessageID: "m" + string(rune('0'+uid)) + "@example.org", Date: time.Now(),
		}
	}

	// Полный проход: два письма, тел ещё нет.
	resp, err := svc.ApplySyncFolder(ctx, contracts.SyncFolderRequest{
		AccountID: accountID, Folder: folder, UIDValidity: 1, Full: true,
		Envelopes: []contracts.Envelope{envelope(10, false, "Первое"), envelope(11, true, "Второе")},
	})
	if err != nil {
		t.Fatalf("ApplySyncFolder: %v", err)
	}
	if len(resp.MissingBodies) != 2 || resp.MissingBodies[0] != 10 || resp.MissingBodies[1] != 11 {
		t.Fatalf("ожидались тела 10 и 11: %+v", resp)
	}
	fold, err := svc.st.GetFolder(ctx, resp.FolderID)
	if err != nil || fold.Total != 2 || fold.Unread != 1 || fold.LastUID != 11 {
		t.Fatalf("папка после полного прохода: %+v, %v", fold, err)
	}

	// Тела приходят от sync отдельной пачкой.
	bodyResp, err := svc.ApplySyncBodies(ctx, contracts.SyncBodiesRequest{
		AccountID: accountID, FolderID: resp.FolderID,
		Raws: []contracts.RawMessage{
			{UID: 10, Raw: []byte("Subject: Первое\r\n\r\nтекст первого")},
			{UID: 11, Raw: []byte("Subject: Второе\r\n\r\nтекст второго")},
		},
	})
	if err != nil {
		t.Fatalf("ApplySyncBodies: %v", err)
	}
	if len(bodyResp.MissingBodies) != 0 {
		t.Fatalf("тела не применились: %+v", bodyResp)
	}
	msgs, err := svc.st.ListFolderMessages(ctx, resp.FolderID, 10)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("письма папки: %+v, %v", msgs, err)
	}
	for _, m := range msgs {
		if raw, berr := svc.st.GetBody(ctx, m.ID); berr != nil || len(raw) == 0 {
			t.Fatalf("у письма %d нет тела: %v", m.UID, berr)
		}
	}

	// Локальное письмо, которого нет на сервере, полный проход удаляет.
	if _, err := svc.st.UpsertMessage(ctx, store.Message{
		AccountID: accountID, FolderID: resp.FolderID, UID: 12,
		Subject: "Пропавшее", FromAddr: "b@example.org", Date: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	resp, err = svc.ApplySyncFolder(ctx, contracts.SyncFolderRequest{
		AccountID: accountID, Folder: folder, UIDValidity: 1, Full: true,
		Envelopes: []contracts.Envelope{envelope(10, true, "Первое"), envelope(11, true, "Второе")},
	})
	if err != nil {
		t.Fatal(err)
	}
	msgs, _ = svc.st.ListFolderMessages(ctx, resp.FolderID, 10)
	if len(msgs) != 2 {
		t.Fatalf("пропавшее письмо не удалено: %+v", msgs)
	}
	// Тела уже есть: missing пуст.
	if len(resp.MissingBodies) != 0 {
		t.Fatalf("тела должны быть на месте: %+v", resp.MissingBodies)
	}

	// Инкрементальный проход добавляет новое, не удаляя старое.
	resp, err = svc.ApplySyncFolder(ctx, contracts.SyncFolderRequest{
		AccountID: accountID, Folder: folder, UIDValidity: 1,
		Incremental: true,
		Envelopes:   []contracts.Envelope{envelope(13, true, "Новое")},
	})
	if err != nil {
		t.Fatal(err)
	}
	msgs, _ = svc.st.ListFolderMessages(ctx, resp.FolderID, 10)
	if len(msgs) != 3 {
		t.Fatalf("инкрементальный проход потерял письма: %+v", msgs)
	}
	if len(resp.MissingBodies) != 1 || resp.MissingBodies[0] != 13 {
		t.Fatalf("ожидалось тело 13: %+v", resp.MissingBodies)
	}

	// Пока есть локальные действия, sync-проход откладывается.
	if err := svc.SetMessageSeen(ctx, msgs[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApplySyncFolder(ctx, contracts.SyncFolderRequest{
		AccountID: accountID, Folder: folder, UIDValidity: 1, Full: true,
		Envelopes: []contracts.Envelope{envelope(10, true, "Первое")},
	}); !errors.Is(err, ErrSyncDeferred) {
		t.Fatalf("ожидалась отложенная синхронизация: %v", err)
	}
	jobs := queuedJobs(t, svc)
	if len(jobs) != 1 {
		t.Fatalf("ожидалось одно действие: %+v", jobs)
	}
	if err := svc.CompleteAction(ctx, jobs[0]); err != nil {
		t.Fatal(err)
	}
	if plan, err = svc.SyncPlan(ctx); err != nil || plan.PendingActions != 0 {
		t.Fatalf("очередь не опустела: %+v, %v", plan, err)
	}
}
