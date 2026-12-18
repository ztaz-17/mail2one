package core

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/platform/config"
	"mail2one/internal/store"
)

// TestDeleteLabelIsLocalFirst: метка удаляется сразу, keywords уходят в очередь.
func TestDeleteLabelIsLocalFirst(t *testing.T) {
	ctx := context.Background()
	svc, accountID, folderID := newLocalLabelService(t)
	messageID, err := svc.st.UpsertMessage(ctx, store.Message{
		AccountID: accountID, FolderID: folderID, UID: 51, Subject: "Письмо",
		FromAddr: "a@example.org", Date: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	label, err := svc.CreateLabel(ctx, "Работа", "work", "blue")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.st.SetMessageLabels(ctx, messageID, []int64{label.ID}); err != nil {
		t.Fatal(err)
	}
	svc.dialer = failDialer{}
	if err := svc.DeleteLabel(ctx, label.ID); err != nil {
		t.Fatalf("удаление метки не должно ждать сеть: %v", err)
	}
	if _, err := svc.st.GetLabel(ctx, label.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("метка осталась локально: %v", err)
	}
	jobs := queuedJobs(t, svc)
	if len(jobs) != 1 || jobs[0].Kind != contracts.ActionKeywords || jobs[0].Folder != "INBOX" ||
		len(jobs[0].UIDs) != 1 || jobs[0].UIDs[0] != 51 || len(jobs[0].Remove) != 1 || jobs[0].Remove[0] != "work" {
		t.Fatalf("ожидалось снятие keyword с письма: %+v", jobs)
	}
}

// TestDraftsAreLocalFirst: сохранение, отправка, отмена и удаление черновика
// меняют локальную базу и ставят IMAP-операции в очередь, не открывая сеть.
func TestDraftsAreLocalFirst(t *testing.T) {
	ctx := context.Background()
	svc, accountID, _ := newLocalLabelService(t)
	if _, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Drafts", Role: "drafts", UIDValidity: 1}); err != nil {
		t.Fatal(err)
	}
	svc.dialer = failDialer{}
	view, err := svc.SaveDraft(ctx, DraftInput{
		AccountID: accountID, FromName: "Я", FromAddr: "me@mail.ru", To: "to@example.org",
		Subject: "Черновик", Text: "текст",
	})
	if err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if view.MessageID == "" {
		t.Fatal("черновик без id")
	}
	if _, err := svc.st.GetDraft(ctx, view.MessageID); err != nil {
		t.Fatalf("черновик не сохранён локально: %v", err)
	}
	jobs := queuedJobs(t, svc)
	if len(jobs) != 1 || jobs[0].Kind != contracts.ActionDraftSave || jobs[0].MessageID != view.MessageID || len(jobs[0].Raw) == 0 {
		t.Fatalf("ожидалось действие draft_save: %+v", jobs)
	}

	// Планируем отправку в будущем, чтобы outbox не отправил сразу.
	if _, err := svc.ScheduleDraft(ctx, view.MessageID, time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("ScheduleDraft: %v", err)
	}
	if item, err := svc.st.GetOutbox(ctx, view.MessageID); err != nil || item.Status != "pending" {
		t.Fatalf("outbox не создан локально: %+v, %v", item, err)
	}
	jobs = queuedJobs(t, svc)
	if len(jobs) != 2 || jobs[1].Kind != contracts.ActionDraftKeywords || len(jobs[1].Add) != 1 || jobs[1].Add[0] != pendingKeyword {
		t.Fatalf("ожидалось действие draft_keywords: %+v", jobs)
	}

	if err := svc.CancelDraftSend(ctx, view.MessageID); err != nil {
		t.Fatalf("CancelDraftSend: %v", err)
	}
	if _, err := svc.st.GetOutbox(ctx, view.MessageID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("outbox не снят: %v", err)
	}
	jobs = queuedJobs(t, svc)
	if len(jobs) != 3 || jobs[2].Kind != contracts.ActionDraftKeywords || len(jobs[2].Remove) != 2 {
		t.Fatalf("ожидалось снятие меток отправки: %+v", jobs)
	}

	if err := svc.DeleteDraft(ctx, view.MessageID); err != nil {
		t.Fatalf("DeleteDraft: %v", err)
	}
	if _, err := svc.st.GetDraft(ctx, view.MessageID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("черновик не удалён локально: %v", err)
	}
	jobs = queuedJobs(t, svc)
	if len(jobs) != 4 || jobs[3].Kind != contracts.ActionDraftDelete {
		t.Fatalf("ожидалось действие draft_delete: %+v", jobs)
	}
}

// TestFoldersAreLocalFirst: папка сразу создаётся/переименовывается/удаляется
// локально, IMAP-операции идут в очередь.
func TestFoldersAreLocalFirst(t *testing.T) {
	ctx := context.Background()
	svc, accountID, _ := newLocalLabelService(t)
	svc.dialer = failDialer{}
	if err := svc.CreateFolder(ctx, accountID, "Новая"); err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	folder, err := svc.folderByName(ctx, accountID, "Новая")
	if err != nil {
		t.Fatalf("папка не появилась локально: %v", err)
	}
	jobs := queuedJobs(t, svc)
	if len(jobs) != 1 || jobs[0].Kind != contracts.ActionFolderCreate || jobs[0].Folder != "Новая" {
		t.Fatalf("ожидалось действие folder_create: %+v", jobs)
	}
	if err := svc.RenameFolder(ctx, folder.ID, "Другая"); err != nil {
		t.Fatalf("RenameFolder: %v", err)
	}
	renamed, err := svc.st.GetFolder(ctx, folder.ID)
	if err != nil || renamed.Name != "Другая" {
		t.Fatalf("папка не переименована локально: %+v, %v", renamed, err)
	}
	jobs = queuedJobs(t, svc)
	if len(jobs) != 2 || jobs[1].Kind != contracts.ActionFolderRename || jobs[1].Folder != "Новая" || jobs[1].Target != "Другая" {
		t.Fatalf("ожидалось действие folder_rename: %+v", jobs)
	}
	if err := svc.DeleteFolder(ctx, folder.ID, true); err != nil {
		t.Fatalf("DeleteFolder: %v", err)
	}
	if _, err := svc.st.GetFolder(ctx, folder.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("папка не удалена локально: %v", err)
	}
	jobs = queuedJobs(t, svc)
	if len(jobs) != 3 || jobs[2].Kind != contracts.ActionFolderDelete || jobs[2].Folder != "Другая" {
		t.Fatalf("ожидалось действие folder_delete: %+v", jobs)
	}
}

// TestFailedFolderCreateCleansOptimisticRowAndNotifies: папка тихо исчезает,
// а клиенту уходит событие с ошибкой.
func TestFailedFolderCreateCleansOptimisticRowAndNotifies(t *testing.T) {
	ctx := context.Background()
	svc, accountID, _ := newLocalLabelService(t)
	// Чтобы TriggerSync после ошибки не запускал локальный проход в тесте.
	svc.cfg.Mode = config.ModeCore
	svc.cfg.SyncURL = "http://127.0.0.1:1"
	svc.dialer = failDialer{}
	if err := svc.CreateFolder(ctx, accountID, "Несозданная"); err != nil {
		t.Fatal(err)
	}
	jobs := queuedJobs(t, svc)
	if len(jobs) != 1 {
		t.Fatalf("ожидалось одно действие: %+v", jobs)
	}
	if err := svc.FailAction(ctx, jobs[0], errors.New("imap: permission denied"), true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.folderByName(ctx, accountID, "Несозданная"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("несостоявшаяся папка осталась: %v", err)
	}
	events, err := svc.EventsAfter(ctx, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range events {
		if ev.Type == "action_error" && strings.Contains(string(ev.Payload), "Не удалось создать папку") {
			found = true
		}
	}
	if !found {
		t.Fatalf("нет события об ошибке папки: %+v", events)
	}
}

// TestFailedFolderRenameRestoresName: при ошибке переименования возвращается
// старое имя, чтобы синк не создал дубликат папки.
func TestFailedFolderRenameRestoresName(t *testing.T) {
	ctx := context.Background()
	svc, accountID, _ := newLocalLabelService(t)
	svc.cfg.Mode = config.ModeCore
	svc.cfg.SyncURL = "http://127.0.0.1:1"
	svc.dialer = failDialer{}
	if err := svc.CreateFolder(ctx, accountID, "Старая"); err != nil {
		t.Fatal(err)
	}
	folder, err := svc.folderByName(ctx, accountID, "Старая")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RenameFolder(ctx, folder.ID, "Новая"); err != nil {
		t.Fatal(err)
	}
	jobs := queuedJobs(t, svc)
	var renameJob contracts.ActionJob
	for _, job := range jobs {
		if job.Kind == contracts.ActionFolderRename {
			renameJob = job
		}
	}
	if renameJob.ID == 0 {
		t.Fatalf("нет задания переименования: %+v", jobs)
	}
	if err := svc.FailAction(ctx, renameJob, errors.New("imap: rename failed"), true); err != nil {
		t.Fatal(err)
	}
	restored, err := svc.st.GetFolder(ctx, folder.ID)
	if err != nil || restored.Name != "Старая" {
		t.Fatalf("имя папки не восстановлено: %+v, %v", restored, err)
	}
}

type recordingSender struct {
	mu    sync.Mutex
	calls int
}

func (s *recordingSender) Send(context.Context, contracts.ServerConfig, string, []string, []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	return nil
}

func (s *recordingSender) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// TestSendIsLocalFirst: Send принимает письмо в локальный outbox и отвечает
// сразу; SMTP выполняет фоновый воркер. Ошибка SMTP не отменяет локальную запись.
func TestSendIsLocalFirst(t *testing.T) {
	ctx := context.Background()
	svc, accountID, _ := newLocalLabelService(t)
	sender := &recordingSender{}
	svc.sender = sender
	if err := svc.Send(ctx, SendInput{
		AccountID: accountID, FromName: "Я", FromAddr: "me@mail.ru",
		To: "to@example.org", Subject: "Тема", Text: "Текст",
	}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		entries, _ := svc.st.ListJournal(ctx, journalSendKind, 10)
		sent := false
		for _, entry := range entries {
			if strings.Contains(entry.Message, "Письмо отправлено") {
				sent = true
			}
		}
		if sent && sender.count() > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("фоновый outbox не отправил письмо: calls=%d", sender.count())
}
