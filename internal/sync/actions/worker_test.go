package actions

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"

	"mail2one/internal/contracts"
)

type failure struct {
	id        int64
	err       error
	permanent bool
}

type fakeHost struct {
	mu          sync.Mutex
	jobs        []contracts.ActionJob
	completed   []int64
	failed      []failure
	markedLocal []int64
	structural  map[int64]bool
	wake        chan struct{}
}

func (h *fakeHost) NextActions(_ context.Context, limit int) ([]contracts.ActionJob, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.jobs) == 0 {
		return nil, nil
	}
	n := len(h.jobs)
	if n > limit {
		n = limit
	}
	out := append([]contracts.ActionJob(nil), h.jobs[:n]...)
	return out, nil
}

func (h *fakeHost) remove(id int64) {
	for i, job := range h.jobs {
		if job.ID == id {
			h.jobs = append(h.jobs[:i], h.jobs[i+1:]...)
			return
		}
	}
}

func (h *fakeHost) CompleteAction(_ context.Context, job contracts.ActionJob) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.completed = append(h.completed, job.ID)
	h.remove(job.ID)
	return nil
}

func (h *fakeHost) FailAction(_ context.Context, job contracts.ActionJob, cause error, permanent bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.failed = append(h.failed, failure{id: job.ID, err: cause, permanent: permanent})
	h.remove(job.ID)
	return nil
}

func (h *fakeHost) AccountConfig(_ context.Context, accountID int64) (contracts.AccountConfig, error) {
	return contracts.AccountConfig{ID: accountID, Email: "me@example.org"}, nil
}

func (h *fakeHost) MarkLabelsLocalOnly(_ context.Context, accountID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.markedLocal = append(h.markedLocal, accountID)
}

func (h *fakeHost) ActionsProcessed(_ context.Context, accountID int64, structural bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.structural == nil {
		h.structural = map[int64]bool{}
	}
	h.structural[accountID] = h.structural[accountID] || structural
}

func (h *fakeHost) ActionsWake() <-chan struct{} { return h.wake }

type fakeSession struct {
	mu             sync.Mutex
	flagsCalls     int
	moveCalls      int
	deleteCalls    int
	closed         int
	failFlags      error
	failMove       error
	failDelete     error
	keywordsErr    error
	createdFolders []string
	renamedFolders []string
	deletedFolders []string
	appended       []string
	appendFlags    [][]string
	deletedByID    []string
	keywordsByID   int
	keywordUIDs    []uint32
}

func (s *fakeSession) SetFlags(_ context.Context, _ string, uid uint32, add, _ []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keywordUIDs = append(s.keywordUIDs, uid)
	for _, flag := range add {
		if flag == "work" {
			return s.keywordsErr
		}
	}
	if s.failFlags != nil {
		return s.failFlags
	}
	s.flagsCalls++
	return nil
}

func (s *fakeSession) MoveMessage(_ context.Context, _, _ string, _ uint32, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failMove != nil {
		return s.failMove
	}
	s.moveCalls++
	return nil
}

func (s *fakeSession) DeleteMessage(_ context.Context, _ string, _ uint32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failDelete != nil {
		return s.failDelete
	}
	s.deleteCalls++
	return nil
}

func (s *fakeSession) CreateFolder(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.createdFolders = append(s.createdFolders, name)
	return nil
}

func (s *fakeSession) RenameFolder(_ context.Context, oldName, newName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.renamedFolders = append(s.renamedFolders, oldName+"->"+newName)
	return nil
}

func (s *fakeSession) DeleteFolder(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deletedFolders = append(s.deletedFolders, name)
	return nil
}

func (s *fakeSession) Append(_ context.Context, folder string, _ []byte, flags []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.appended = append(s.appended, folder)
	s.appendFlags = append(s.appendFlags, append([]string(nil), flags...))
	return nil
}

func (s *fakeSession) DeleteByMessageID(_ context.Context, folder, messageID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deletedByID = append(s.deletedByID, folder+"/"+messageID)
	return nil
}

func (s *fakeSession) SetKeywordsByMessageID(_ context.Context, _ string, _ string, _, _ []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keywordsByID++
	return nil
}

func (s *fakeSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed++
	return nil
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestWorkerAppliesQueuedActions(t *testing.T) {
	host := &fakeHost{wake: make(chan struct{}), jobs: []contracts.ActionJob{
		{ID: 1, AccountID: 7, Kind: contracts.ActionFlags, Folder: "INBOX", UIDs: []uint32{10, 11}, Add: []string{"\\Seen"}},
		{ID: 2, AccountID: 7, Kind: contracts.ActionKeywords, Folder: "INBOX", UID: 12, Add: []string{"work"}},
		{ID: 3, AccountID: 7, Kind: contracts.ActionMove, Folder: "INBOX", UID: 13, Target: "Trash", MessageID: "m13@example.org"},
		{ID: 4, AccountID: 7, Kind: contracts.ActionDelete, Folder: "Trash", UID: 14},
	}}
	session := &fakeSession{keywordsErr: contracts.ErrKeywordsUnsupported}
	var opened int
	worker := NewWithOpener(host, quietLog(), func(context.Context, contracts.AccountConfig) (Session, error) {
		opened++
		return session, nil
	})
	worker.process(context.Background())

	if opened != 1 || session.closed != 1 {
		t.Fatalf("сессий открыто=%d закрыто=%d", opened, session.closed)
	}
	if session.flagsCalls != 2 || session.moveCalls != 1 || session.deleteCalls != 1 {
		t.Fatalf("вызовы: flags=%d move=%d delete=%d", session.flagsCalls, session.moveCalls, session.deleteCalls)
	}
	if len(host.completed) != 4 || len(host.failed) != 0 {
		t.Fatalf("завершено=%v ошибки=%v", host.completed, host.failed)
	}
	if len(host.markedLocal) != 1 || host.markedLocal[0] != 7 {
		t.Fatalf("ящик не помечен локальным для keywords: %v", host.markedLocal)
	}
	if !host.structural[7] {
		t.Fatal("перенос/удаление должны запросить синхронизацию")
	}
}

func TestWorkerSchedulesRetryAndPermanentFailure(t *testing.T) {
	host := &fakeHost{wake: make(chan struct{}), jobs: []contracts.ActionJob{
		{ID: 1, AccountID: 7, Kind: contracts.ActionFlags, Folder: "INBOX", UID: 20, Add: []string{"\\Flagged"}},
		{ID: 2, AccountID: 7, Kind: contracts.ActionMove, Folder: "INBOX", UID: 21, Target: "Trash", MessageID: "m21@example.org"},
	}}
	session := &fakeSession{failFlags: errors.New("imap: timeout"), failMove: contracts.ErrConflict}
	worker := NewWithOpener(host, quietLog(), func(context.Context, contracts.AccountConfig) (Session, error) {
		return session, nil
	})
	worker.process(context.Background())

	if len(host.completed) != 0 || len(host.failed) != 2 {
		t.Fatalf("завершено=%v ошибки=%+v", host.completed, host.failed)
	}
	byID := map[int64]failure{}
	for _, f := range host.failed {
		byID[f.id] = f
	}
	if byID[1].permanent {
		t.Fatal("таймаут не должен быть постоянной ошибкой")
	}
	if !byID[2].permanent {
		t.Fatal("конфликт на сервере должен быть постоянной ошибкой")
	}
	if !host.structural[7] {
		t.Fatal("неудачный перенос всё равно требует сверки синхронизацией")
	}
}

func TestWorkerOpenFailureSchedulesRetry(t *testing.T) {
	host := &fakeHost{wake: make(chan struct{}), jobs: []contracts.ActionJob{
		{ID: 1, AccountID: 7, Kind: contracts.ActionDelete, Folder: "INBOX", UID: 1},
		{ID: 2, AccountID: 7, Kind: contracts.ActionFlags, Folder: "INBOX", UID: 2, Add: []string{"\\Seen"}},
	}}
	worker := NewWithOpener(host, quietLog(), func(context.Context, contracts.AccountConfig) (Session, error) {
		return nil, errors.New("imap: connection refused")
	})
	worker.process(context.Background())
	if len(host.failed) != 2 || len(host.completed) != 0 {
		t.Fatalf("ошибки=%+v завершено=%v", host.failed, host.completed)
	}
	for _, f := range host.failed {
		if f.permanent {
			t.Fatalf("ошибка соединения не постоянная: %+v", f)
		}
	}
	if host.structural[7] {
		t.Fatal("сессия не открылась, структурных изменений не было")
	}
}

func TestWorkerFolderAndDraftActions(t *testing.T) {
	host := &fakeHost{wake: make(chan struct{}), jobs: []contracts.ActionJob{
		{ID: 1, AccountID: 7, Kind: contracts.ActionFolderCreate, Folder: "Новая"},
		{ID: 2, AccountID: 7, Kind: contracts.ActionFolderRename, Folder: "Новая", Target: "Переименованная"},
		{ID: 3, AccountID: 7, Kind: contracts.ActionFolderDelete, Folder: "Переименованная"},
		{ID: 4, AccountID: 7, Kind: contracts.ActionDraftSave, Folder: "Drafts", MessageID: "<d@x>", Raw: []byte("raw draft")},
		{ID: 5, AccountID: 7, Kind: contracts.ActionDraftKeywords, Folder: "Drafts", MessageID: "<d@x>", Add: []string{"pending"}},
		{ID: 6, AccountID: 7, Kind: contracts.ActionDraftDelete, Folder: "Drafts", MessageID: "<d@x>"},
		{ID: 7, AccountID: 7, Kind: contracts.ActionKeywords, Folder: "INBOX", UIDs: []uint32{31, 32}, Remove: []string{"work"}},
	}}
	session := &fakeSession{}
	worker := NewWithOpener(host, quietLog(), func(context.Context, contracts.AccountConfig) (Session, error) {
		return session, nil
	})
	worker.process(context.Background())

	if len(host.completed) != 7 || len(host.failed) != 0 {
		t.Fatalf("завершено=%v ошибки=%v", host.completed, host.failed)
	}
	if len(session.createdFolders) != 1 || session.createdFolders[0] != "Новая" {
		t.Fatalf("папки create: %v", session.createdFolders)
	}
	if len(session.renamedFolders) != 1 || session.renamedFolders[0] != "Новая->Переименованная" {
		t.Fatalf("папки rename: %v", session.renamedFolders)
	}
	if len(session.deletedFolders) != 1 || session.deletedFolders[0] != "Переименованная" {
		t.Fatalf("папки delete: %v", session.deletedFolders)
	}
	if len(session.appended) != 1 || session.appended[0] != "Drafts" {
		t.Fatalf("черновик не добавлен: %v", session.appended)
	}
	// Черновик сохраняется прочитанным: иначе после смены ящика он становится
	// непрочитанным и попадает в счётчик «Непрочитанное».
	flags := session.appendFlags[0]
	hasDraft, hasSeen := false, false
	for _, flag := range flags {
		if flag == "\\Draft" {
			hasDraft = true
		}
		if flag == "\\Seen" {
			hasSeen = true
		}
	}
	if !hasDraft || !hasSeen {
		t.Fatalf("флаги черновика при Append: %v, ожидались \\Draft и \\Seen", flags)
	}
	// DeleteByMessageID: одна старая копия перед Append и одна при удалении.
	if len(session.deletedByID) != 2 || session.deletedByID[0] != "Drafts/<d@x>" || session.deletedByID[1] != "Drafts/<d@x>" {
		t.Fatalf("копии черновика: %v", session.deletedByID)
	}
	if session.keywordsByID != 1 {
		t.Fatalf("keywords черновика: %d", session.keywordsByID)
	}
	if len(session.keywordUIDs) != 2 || session.keywordUIDs[0] != 31 || session.keywordUIDs[1] != 32 {
		t.Fatalf("keywords метки по UID: %v", session.keywordUIDs)
	}
	if !host.structural[7] {
		t.Fatal("папки должны запросить синхронизацию")
	}
}
