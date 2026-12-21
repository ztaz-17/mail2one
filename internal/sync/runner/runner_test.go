package runner

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"mail2one/internal/contracts"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

type fakeCore struct {
	mu            sync.Mutex
	plan          contracts.SyncPlan
	folderReqs    []contracts.SyncFolderRequest
	bodyReqs      []contracts.SyncBodiesRequest
	finishes      []contracts.SyncFinishRequest
	states        []contracts.SyncState
	folderMissing []uint32
	bodyResponses [][]uint32
	deferred      bool
	folderStatus  int
	finishCalled  bool
}

func (f *fakeCore) handler() http.Handler {
	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /internal/sync/plan", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		write(w, http.StatusOK, f.plan)
	})
	mux.HandleFunc("POST /internal/sync/folder", func(w http.ResponseWriter, r *http.Request) {
		var req contracts.SyncFolderRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			write(w, http.StatusBadRequest, map[string]string{"error": "bad"})
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.folderReqs = append(f.folderReqs, req)
		if f.deferred {
			write(w, http.StatusConflict, map[string]string{"error": "sync.deferred"})
			return
		}
		if f.folderStatus != 0 {
			write(w, f.folderStatus, map[string]string{"error": "fail"})
			return
		}
		write(w, http.StatusOK, contracts.SyncFolderResponse{FolderID: 1, MissingBodies: f.folderMissing})
	})
	mux.HandleFunc("POST /internal/sync/bodies", func(w http.ResponseWriter, r *http.Request) {
		var req contracts.SyncBodiesRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			write(w, http.StatusBadRequest, map[string]string{"error": "bad"})
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.bodyReqs = append(f.bodyReqs, req)
		var missing []uint32
		if len(f.bodyResponses) > 0 {
			missing = f.bodyResponses[0]
			f.bodyResponses = f.bodyResponses[1:]
		}
		write(w, http.StatusOK, contracts.SyncBodiesResponse{MissingBodies: missing})
	})
	mux.HandleFunc("POST /internal/sync/finish", func(w http.ResponseWriter, r *http.Request) {
		var req contracts.SyncFinishRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.finishCalled = true
		f.finishes = append(f.finishes, req)
		f.mu.Unlock()
		write(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /internal/sync/state", func(w http.ResponseWriter, r *http.Request) {
		var st contracts.SyncState
		_ = json.NewDecoder(r.Body).Decode(&st)
		f.mu.Lock()
		f.states = append(f.states, st)
		f.mu.Unlock()
		write(w, http.StatusOK, map[string]bool{"ok": true})
	})
	return mux
}

type fakeSyncSession struct {
	mu             sync.Mutex
	folders        []contracts.FolderInfo
	envelopes      map[string][]contracts.Envelope
	newEnvelopes   map[string][]contracts.Envelope
	raws           map[uint32][]byte
	fetchFullCalls int
	fetchNewCalls  int
	rawCalls       int
	watched        []string
	closed         bool
}

func (s *fakeSyncSession) ListFolders(context.Context) ([]contracts.FolderInfo, error) {
	return s.folders, nil
}

func (s *fakeSyncSession) FetchEnvelopes(_ context.Context, folder string) (contracts.FolderInfo, []contracts.Envelope, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fetchFullCalls++
	info := contracts.FolderInfo{Name: folder, Role: "inbox", Delimiter: '/', UIDValidity: 7, NumMessages: uint32(len(s.envelopes[folder]))}
	return info, s.envelopes[folder], nil
}

func (s *fakeSyncSession) FetchNewEnvelopes(_ context.Context, folder string, sinceUID uint32) (contracts.FolderInfo, []contracts.Envelope, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fetchNewCalls++
	total := 0
	for _, f := range s.folders {
		if f.Name == folder {
			total = int(f.NumMessages)
			break
		}
	}
	env := s.newEnvelopes[folder]
	info := contracts.FolderInfo{Name: folder, Delimiter: '/', UIDValidity: 7, NumMessages: uint32(total + len(env))}
	_ = sinceUID
	return info, env, nil
}

func (s *fakeSyncSession) FetchRaw(_ context.Context, _ string, uids []uint32) ([]contracts.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rawCalls++
	var out []contracts.RawMessage
	for _, uid := range uids {
		out = append(out, contracts.RawMessage{UID: uid, Raw: s.raws[uid]})
	}
	return out, nil
}

func (s *fakeSyncSession) Watch(_ context.Context, folder string) error {
	s.watched = append(s.watched, folder)
	return nil
}

func (s *fakeSyncSession) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

func newTestRunner(t *testing.T, core *fakeCore, session *fakeSyncSession) *Runner {
	t.Helper()
	srv := httptest.NewServer(core.handler())
	t.Cleanup(srv.Close)
	client, err := NewClient(srv.URL, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	return &Runner{
		log:      quietLog(),
		client:   client,
		requests: make(chan syncRequest, 4),
		open: func(context.Context, contracts.AccountConfig) (syncSession, error) {
			return session, nil
		},
	}
}

func testAccount(folders ...contracts.SyncPlanFolder) contracts.SyncPlanAccount {
	return contracts.SyncPlanAccount{
		ID: 1, Email: "me@example.org", Config: contracts.AccountConfig{ID: 1, Email: "me@example.org"},
		Folders: folders,
	}
}

func envelope(uid uint32) contracts.Envelope {
	return contracts.Envelope{UID: uid, Subject: "Письмо", FromAddr: "a@example.org"}
}

func TestRunnerFullPassAppliesFolderAndBodies(t *testing.T) {
	core := &fakeCore{
		plan:          contracts.SyncPlan{Accounts: []contracts.SyncPlanAccount{testAccount()}},
		folderMissing: []uint32{1, 2},
		// Первая пачка тел оставляет письмо 2, вторая закрывает всё.
		bodyResponses: [][]uint32{{2}, {}},
	}
	session := &fakeSyncSession{
		folders:   []contracts.FolderInfo{{Name: "INBOX", Role: "inbox", Delimiter: '/', UIDValidity: 7, NumMessages: 2}},
		envelopes: map[string][]contracts.Envelope{"INBOX": {envelope(1), envelope(2)}},
		raws:      map[uint32][]byte{1: []byte("one"), 2: []byte("two")},
	}
	runner := newTestRunner(t, core, session)
	runner.handleRequest(context.Background(), syncRequest{})

	core.mu.Lock()
	defer core.mu.Unlock()
	if len(core.folderReqs) != 1 {
		t.Fatalf("ожидался один ApplyFolder: %+v", core.folderReqs)
	}
	req := core.folderReqs[0]
	if !req.Full || req.Incremental || req.AccountID != 1 || req.Folder.Name != "INBOX" || req.UIDValidity != 7 {
		t.Fatalf("неверный запрос папки: %+v", req)
	}
	if len(req.Envelopes) != 2 {
		t.Fatalf("письма не отправлены: %+v", req.Envelopes)
	}
	if len(core.bodyReqs) != 2 || len(core.bodyReqs[0].Raws) != 2 || len(core.bodyReqs[1].Raws) != 1 {
		t.Fatalf("тела должны догружаться двумя пачками: %+v", core.bodyReqs)
	}
	if len(core.finishes) != 1 || len(core.finishes[0].Accounts) != 1 || core.finishes[0].Accounts[0].Error != "" {
		t.Fatalf("проход не завершён: %+v", core.finishes)
	}
	if len(core.states) == 0 || core.states[len(core.states)-1].Running {
		t.Fatalf("состояние не сброшено: %+v", core.states)
	}
	if !session.closed {
		t.Fatal("сессия не закрыта")
	}
}

func TestRunnerIncrementalFolderPass(t *testing.T) {
	core := &fakeCore{
		plan: contracts.SyncPlan{Accounts: []contracts.SyncPlanAccount{
			testAccount(contracts.SyncPlanFolder{Name: "INBOX", UIDValidity: 7, LastUID: 5, Total: 2}),
		}},
		folderMissing: []uint32{6},
	}
	session := &fakeSyncSession{
		folders:      []contracts.FolderInfo{{Name: "INBOX", Role: "inbox", Delimiter: '/', UIDValidity: 7, NumMessages: 2}},
		envelopes:    map[string][]contracts.Envelope{"INBOX": {envelope(1), envelope(2)}},
		newEnvelopes: map[string][]contracts.Envelope{"INBOX": {envelope(6)}},
		raws:         map[uint32][]byte{6: []byte("six")},
	}
	runner := newTestRunner(t, core, session)
	runner.handleRequest(context.Background(), syncRequest{AccountID: 1, Folder: "INBOX"})

	core.mu.Lock()
	defer core.mu.Unlock()
	if session.fetchFullCalls != 0 || session.fetchNewCalls != 1 {
		t.Fatalf("должен быть только инкрементальный запрос: full=%d new=%d", session.fetchFullCalls, session.fetchNewCalls)
	}
	if len(core.folderReqs) != 1 {
		t.Fatalf("ожидался один ApplyFolder: %+v", core.folderReqs)
	}
	if req := core.folderReqs[0]; req.Full || !req.Incremental {
		t.Fatalf("ожидался инкрементальный ApplyFolder: %+v", req)
	}
	if len(core.bodyReqs) != 1 || core.bodyReqs[0].Raws[0].UID != 6 {
		t.Fatalf("тело нового письма не догружено: %+v", core.bodyReqs)
	}
	if !core.finishCalled {
		t.Fatal("проход не завершён")
	}
}

func TestRunnerStopsWhenCoreDefers(t *testing.T) {
	core := &fakeCore{
		plan:     contracts.SyncPlan{Accounts: []contracts.SyncPlanAccount{testAccount()}},
		deferred: true,
	}
	session := &fakeSyncSession{
		folders:   []contracts.FolderInfo{{Name: "INBOX", Role: "inbox", Delimiter: '/', UIDValidity: 7}},
		envelopes: map[string][]contracts.Envelope{"INBOX": {envelope(1)}},
		raws:      map[uint32][]byte{1: []byte("one")},
	}
	runner := newTestRunner(t, core, session)
	runner.handleRequest(context.Background(), syncRequest{})

	core.mu.Lock()
	defer core.mu.Unlock()
	if len(core.folderReqs) != 1 {
		t.Fatalf("ожидался один запрос папки: %+v", core.folderReqs)
	}
	if core.finishCalled {
		t.Fatal("при отложенном проходе Finish не нужен")
	}
	if session.fetchFullCalls != 1 || session.rawCalls != 0 {
		t.Fatalf("после deferred не должно быть тел: full=%d raw=%d", session.fetchFullCalls, session.rawCalls)
	}
	last := core.states[len(core.states)-1]
	if last.Running || last.Progress != "отложено" {
		t.Fatalf("состояние отложенного прохода: %+v", last)
	}
}

func TestRunnerPlanWaitWhenPendingActions(t *testing.T) {
	core := &fakeCore{plan: contracts.SyncPlan{PendingActions: 1, Accounts: []contracts.SyncPlanAccount{testAccount()}}}
	session := &fakeSyncSession{folders: []contracts.FolderInfo{{Name: "INBOX"}}}
	runner := newTestRunner(t, core, session)
	runner.handleRequest(context.Background(), syncRequest{})
	core.mu.Lock()
	defer core.mu.Unlock()
	if session.fetchFullCalls != 0 || session.fetchNewCalls != 0 {
		t.Fatal("при очереди действий IMAP не должен дёргаться")
	}
	if len(core.folderReqs) != 0 || core.finishCalled {
		t.Fatal("при очереди действий не должно быть записи в core")
	}
}

type fakeMailOpsSession struct {
	*fakeSyncSession
	appended       []string
	deletedByID    []string
	keywordsCalls  int
	foldersCreated []string
}

func (s *fakeMailOpsSession) SetFlags(context.Context, string, uint32, []string, []string) error {
	return nil
}
func (s *fakeMailOpsSession) MoveMessage(context.Context, string, string, uint32, string) error {
	return nil
}
func (s *fakeMailOpsSession) DeleteMessage(context.Context, string, uint32) error { return nil }
func (s *fakeMailOpsSession) CreateFolder(_ context.Context, name string) error {
	s.foldersCreated = append(s.foldersCreated, name)
	return nil
}
func (s *fakeMailOpsSession) RenameFolder(context.Context, string, string) error { return nil }
func (s *fakeMailOpsSession) DeleteFolder(context.Context, string) error         { return nil }
func (s *fakeMailOpsSession) Append(_ context.Context, folder string, _ []byte, _ []string) error {
	s.appended = append(s.appended, folder)
	return nil
}
func (s *fakeMailOpsSession) DeleteByMessageID(_ context.Context, folder, messageID string) error {
	s.deletedByID = append(s.deletedByID, folder+"/"+messageID)
	return nil
}
func (s *fakeMailOpsSession) SetKeywordsByMessageID(context.Context, string, string, []string, []string) error {
	s.keywordsCalls++
	return nil
}

func TestRunnerMailOpsDispatch(t *testing.T) {
	base := &fakeSyncSession{
		folders: []contracts.FolderInfo{{Name: "Drafts", Role: "drafts"}},
	}
	session := &fakeMailOpsSession{fakeSyncSession: base}
	opened := 0
	runner := &Runner{
		log: quietLog(),
		openMail: func(context.Context, contracts.AccountConfig) (mailOpsSession, error) {
			opened++
			return session, nil
		},
	}
	ctx := context.Background()
	cfg := contracts.AccountConfig{Email: "me@example.org"}
	if _, err := runner.runMailOp(ctx, contracts.MailOpRequest{Op: contracts.MailOpOpen, Account: cfg}); err != nil {
		t.Fatal(err)
	}
	if err := func() error {
		_, err := runner.runMailOp(ctx, contracts.MailOpRequest{Op: contracts.MailOpAppend, Account: cfg, Folder: "Drafts", Raw: []byte("raw"), Flags: []string{"\\Draft"}})
		return err
	}(); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.runMailOp(ctx, contracts.MailOpRequest{Op: contracts.MailOpDeleteByMessageID, Account: cfg, Folder: "Drafts", MessageID: "<m@x>"}); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.runMailOp(ctx, contracts.MailOpRequest{Op: contracts.MailOpCreateFolder, Account: cfg, Name: "Новая"}); err != nil {
		t.Fatal(err)
	}
	if opened != 4 || len(session.appended) != 1 || session.appended[0] != "Drafts" {
		t.Fatalf("вызовы: open=%d appended=%v", opened, session.appended)
	}
	if len(session.deletedByID) != 1 || session.deletedByID[0] != "Drafts/<m@x>" {
		t.Fatalf("удаление по Message-ID: %v", session.deletedByID)
	}
	if len(session.foldersCreated) != 1 || session.foldersCreated[0] != "Новая" {
		t.Fatalf("папки: %v", session.foldersCreated)
	}
}

func TestSplitRawMessages(t *testing.T) {
	raws := []contracts.RawMessage{
		{UID: 1, Raw: make([]byte, 5)},
		{UID: 2, Raw: make([]byte, 5)},
		{UID: 3, Raw: make([]byte, 20)},
		{UID: 4, Raw: make([]byte, 5)},
	}
	chunks := splitRawMessages(raws, 2, 10)
	if len(chunks) != 3 {
		t.Fatalf("ожидались 3 пачки: %d", len(chunks))
	}
	if len(chunks[0]) != 2 || chunks[0][0].UID != 1 || chunks[0][1].UID != 2 {
		t.Fatalf("первая пачка: %+v", chunks[0])
	}
	// Большое письмо не смешивается с соседним, даже если оно одно больше лимита.
	if len(chunks[1]) != 1 || chunks[1][0].UID != 3 {
		t.Fatalf("вторая пачка: %+v", chunks[1])
	}
	if len(chunks[2]) != 1 || chunks[2][0].UID != 4 {
		t.Fatalf("третья пачка: %+v", chunks[2])
	}
}
