package core

import (
	"context"
	"errors"
	"strings"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/messages"
	"mail2one/internal/store"
)

// ErrSyncRunning синхронизация уже идёт.
var ErrSyncRunning = errors.New("core: синхронизация уже идёт")

// ErrSyncDeferred синхронизация отложена: в action_queue есть локальные
// изменения, которые sync-воркер ещё не применил на сервере. Иначе полный
// проход затёр бы оптимистичное состояние устаревшими данными.
var ErrSyncDeferred = errors.New("core: синхронизация отложена до применения действий")

// errSyncDeferred оставлен для внутренних проверок и тестов.
var errSyncDeferred = ErrSyncDeferred

// StartBackground запускает начальную синхронизацию, периодический досмотр
// Останавливается по отмене контекста.
func (s *Service) StartBackground(ctx context.Context) {
	s.StartOutboxWorker(ctx)
	s.startIdleLoop(ctx)
	go func() {
		s.backfillEncodedHeaders(ctx)
		s.backfillSearch(ctx)
		s.runSync(ctx)
		syncTick := time.NewTicker(s.cfg.SyncEvery)
		defer syncTick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-syncTick.C:
				s.runSync(ctx)
			}
		}
	}()
}

// TriggerSync запускает синхронизацию в фоне и сразу возвращает управление.
// В режиме core это команда sync-процессу; в all/sync - локальный проход.
func (s *Service) TriggerSync() {
	if s.remoteSync() {
		go s.requestRemoteSync(0, "")
		return
	}
	s.bgWG.Add(1)
	go func() {
		defer s.bgWG.Done()
		s.runSync(context.Background())
	}()
}

// WaitBackground ждёт запущенные фоновые проходы синка.
func (s *Service) WaitBackground() {
	s.bgWG.Wait()
}

// SyncStatus отдаёт состояние последнего прохода.
func (s *Service) SyncStatus() SyncStatus {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	return s.syncState
}

func (s *Service) setSyncState(fn func(*SyncStatus)) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	fn(&s.syncState)
}

func (s *Service) runSync(ctx context.Context) {
	if s.Locked() {
		return
	}
	accounts, err := s.st.ListAccounts(ctx)
	if err != nil {
		s.setSyncState(func(st *SyncStatus) { st.LastError = err.Error() })
		return
	}
	s.runSyncAccounts(ctx, accounts)
}

// runSyncAccounts синхронизирует заданный набор ящиков под общей блокировкой.
func (s *Service) runSyncAccounts(ctx context.Context, accounts []store.Account) {
	if s.actionsPending(ctx) {
		s.log.Info("синхронизация отложена: есть очередь действий")
		return
	}
	s.syncMu.Lock()
	if s.syncState.Running {
		s.syncMu.Unlock()
		return
	}
	s.syncState.Running = true
	s.syncState.LastError = ""
	s.syncState.Progress = "подготовка"
	s.syncMu.Unlock()
	defer func() {
		s.syncMu.Lock()
		s.syncState.Running = false
		s.syncState.LastAt = time.Now()
		s.syncMu.Unlock()
	}()

	for _, account := range accounts {
		if !account.Enabled {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		if err := s.syncAccount(ctx, account); err != nil {
			if errors.Is(err, errSyncDeferred) {
				s.log.Info("синхронизация отложена: есть очередь действий", "account", account.Email)
				return
			}
			s.log.Error("синхронизация ящика", "account", account.Email, "error", err)
			_ = s.addJournal(ctx, journalSyncKind, account.ID,
				"Ошибка синхронизации "+account.Email, err.Error())
			s.setSyncState(func(st *SyncStatus) {
				st.LastError = account.Email + ": " + err.Error()
			})
		} else {
			_ = s.addJournal(ctx, journalSyncKind, account.ID,
				"Синхронизация завершена: "+account.Email, "все папки прочитаны")
		}
	}
	s.finishSync(ctx)
}

// finishSync общие шаги после синхронизации: журнал, правила, автоответчик,
// напоминания и событие для интерфейса.
func (s *Service) finishSync(ctx context.Context) {
	s.trimJournal(ctx)
	s.ApplyEnabledRules(ctx)
	s.processAutoresponder(ctx)
	s.processSenderLists(ctx)
	s.resolveAwaitingReplies(ctx)
	s.BroadcastEvent("sync")
}

func (s *Service) syncAccount(ctx context.Context, account store.Account) error {
	return s.syncAccountFolders(ctx, account, "")
}

// syncAccountFolders синхронизирует все папки ящика или только одну (по IDLE).
func (s *Service) syncAccountFolders(ctx context.Context, account store.Account, onlyFolder string) error {
	if s.actionsPending(ctx) {
		return errSyncDeferred
	}
	cfg, err := s.accountConfig(ctx, account)
	if err != nil {
		return err
	}
	session, err := s.dialer.Open(ctx, cfg)
	if err != nil {
		return err
	}
	defer session.Close()

	folders, err := session.ListFolders(ctx)
	if err != nil {
		return err
	}
	labelList, err := s.st.ListLabels(ctx)
	if err != nil {
		return err
	}
	labelCache := make(map[string]int64, len(labelList))
	for _, label := range labelList {
		labelCache[label.Keyword] = label.ID
	}
	for _, fi := range folders {
		if onlyFolder != "" && fi.Name != onlyFolder {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.setSyncState(func(st *SyncStatus) {
			st.Progress = account.Email + ": " + fi.Name
		})
		if onlyFolder != "" {
			handled, ierr := s.syncFolderIncremental(ctx, session, account, fi, labelCache)
			if errors.Is(ierr, errSyncDeferred) {
				return errSyncDeferred
			}
			if ierr == nil && handled {
				continue
			}
			if ierr != nil {
				s.log.Warn("инкрементальная синхронизация папки", "folder", fi.Name, "error", ierr)
			}
		}
		if err := s.syncFolder(ctx, session, account, fi, labelCache); err != nil {
			if errors.Is(err, errSyncDeferred) {
				return errSyncDeferred
			}
			_ = s.addJournal(ctx, journalSyncKind, account.ID,
				"Ошибка папки "+fi.Name, err.Error())
			s.log.Error("синхронизация папки", "folder", fi.Name, "error", err)
		}
	}
	return nil
}

type pendingLabel struct {
	id       int64
	keywords []string
}

// storeEnvelopes раскладывает заголовки писем в локальную базу и возвращает
// данные для переписывания меток и удаления пропавших писем.
func (s *Service) storeEnvelopes(ctx context.Context, account store.Account, folderID int64, envelopes []contracts.Envelope) (unread int, maxUID uint32, serverUIDs map[uint32]bool, pending []pendingLabel, err error) {
	serverUIDs = make(map[uint32]bool, len(envelopes))
	pending = make([]pendingLabel, 0, len(envelopes))
	for _, e := range envelopes {
		serverUIDs[e.UID] = true
		// Черновик — это собственное письмо пользователя, он не должен
		// становиться непрочитанным после сохранения/переноса в другой ящик.
		seen := hasFlag(e.Flags, "\\Seen") || hasFlag(e.Flags, "\\Draft")
		if !seen {
			unread++
		}
		if e.UID > maxUID {
			maxUID = e.UID
		}
		messageID, uerr := s.st.UpsertMessage(ctx, store.Message{
			AccountID:  account.ID,
			FolderID:   folderID,
			UID:        e.UID,
			MessageID:  e.MessageID,
			Subject:    decodeHeaderWords(e.Subject),
			FromName:   unescapeDisplayName(decodeHeaderWords(e.FromName)),
			FromAddr:   e.FromAddr,
			ToAddrs:    strings.Join(e.To, ", "),
			Date:       e.Date,
			InternalAt: e.InternalAt,
			Size:       e.Size,
			Seen:       seen,
			Flagged:    hasFlag(e.Flags, "\\Flagged"),
			Answered:   hasFlag(e.Flags, "\\Answered"),
			Draft:      hasFlag(e.Flags, "\\Draft"),
		})
		if uerr != nil {
			return 0, 0, nil, nil, uerr
		}
		// Пишем в pending все письма: так снимаются метки, убранные на сервере.
		pending = append(pending, pendingLabel{id: messageID, keywords: labelKeywords(e.Flags)})
	}
	return unread, maxUID, serverUIDs, pending, nil
}

// syncEnvelopeLabels переписывает метки, только если набор keywords на сервере
// изменился.
func (s *Service) syncEnvelopeLabels(ctx context.Context, accountID int64, pending []pendingLabel, labelCache map[string]int64) error {
	if len(pending) == 0 {
		return nil
	}
	// Сервер не принимает keywords: метки ящика локальные, не затираем их.
	if s.labelsLocalOnly(ctx, accountID) {
		return nil
	}
	ids := make([]int64, 0, len(pending))
	for _, item := range pending {
		ids = append(ids, item.id)
	}
	existing, err := s.st.LabelsForMessages(ctx, ids)
	if err != nil {
		return err
	}
	for _, item := range pending {
		if sameLabelSet(existing[item.id], item.keywords) {
			continue
		}
		labelIDs, err := s.ensureLabels(ctx, item.keywords, labelCache)
		if err != nil {
			return err
		}
		if err := s.st.SetMessageLabels(ctx, item.id, labelIDs); err != nil {
			return err
		}
	}
	return nil
}

// fetchMissingBodies догружает тела писем, которых ещё нет в локальной копии.
func (s *Service) fetchMissingBodies(ctx context.Context, session MailSession, folderName string, folderID int64) error {
	for {
		missing, err := s.st.ListMissingBodies(ctx, folderID, 20)
		if err != nil {
			return err
		}
		if len(missing) == 0 {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		uids := make([]uint32, 0, len(missing))
		byUID := make(map[uint32]store.Message, len(missing))
		for _, m := range missing {
			uids = append(uids, m.UID)
			byUID[m.UID] = m
		}
		raws, err := session.FetchRaw(ctx, folderName, uids)
		if err != nil {
			return err
		}
		for _, raw := range raws {
			msg, ok := byUID[raw.UID]
			if !ok {
				continue
			}
			snippet, bodyText, hasAttach, perr := messages.ParseForIndex(raw.Raw)
			if perr != nil {
				s.log.Warn("разбор письма для списка", "uid", raw.UID, "error", perr)
			}
			if err := s.st.SetBody(ctx, msg.ID, raw.Raw, snippet, hasAttach); err != nil {
				return err
			}
			if meta, merr := s.st.GetMessage(ctx, msg.ID); merr == nil {
				if perr != nil {
					bodyText = ""
				}
				if err := s.st.IndexMessage(ctx, meta.ID, meta.Subject, bodyText, meta.FromName, meta.FromAddr); err != nil {
					s.log.Warn("индекс письма", "message_id", meta.ID, "error", err)
				}
			}
		}
	}
}

func (s *Service) syncFolder(ctx context.Context, session MailSession, account store.Account, fi contracts.FolderInfo, labelCache map[string]int64) error {
	if s.actionsPending(ctx) {
		return errSyncDeferred
	}
	info, envelopes, err := session.FetchEnvelopes(ctx, fi.Name)
	if err != nil {
		return err
	}
	if fi.Delimiter == 0 {
		fi.Delimiter = info.Delimiter
	}
	folderID, err := s.st.UpsertFolder(ctx, store.Folder{
		AccountID:   account.ID,
		Name:        fi.Name,
		Delimiter:   string(fi.Delimiter),
		Role:        fi.Role,
		UIDValidity: info.UIDValidity,
	})
	if err != nil {
		return err
	}

	if s.actionsPending(ctx) {
		return errSyncDeferred
	}
	unread, maxUID, serverUIDs, pending, err := s.storeEnvelopes(ctx, account, folderID, envelopes)
	if err != nil {
		return err
	}
	if s.actionsPending(ctx) {
		return errSyncDeferred
	}
	if err := s.syncEnvelopeLabels(ctx, account.ID, pending, labelCache); err != nil {
		return err
	}

	// Убираем локальные письма, которых больше нет на сервере: их удалили
	// или перенесли в другом клиенте.
	localUIDs, err := s.st.ListFolderUIDs(ctx, folderID)
	if err != nil {
		return err
	}
	for uid, localID := range localUIDs {
		if !serverUIDs[uid] {
			if err := s.st.DeleteMessage(ctx, localID); err != nil {
				s.log.Warn("удаление локальной копии", "message_id", localID, "error", err)
			}
			if unread > 0 {
				unread--
			}
		}
	}

	if err := s.fetchMissingBodies(ctx, session, fi.Name, folderID); err != nil {
		return err
	}
	if err := s.st.RecalcFolderCounts(ctx, folderID); err != nil {
		return err
	}
	if err := s.st.UpdateFolderState(ctx, folderID, maxUID, len(envelopes), unread); err != nil {
		return err
	}
	return nil
}

// syncFolderIncremental обновляет папку после IDLE только новыми письмами.
// Возвращает false, если нужен полный проход (удаления, смена UIDVALIDITY,
// первый синк папки). Один новый UID в INBOX — вместо обхода всех 350 писем.
func (s *Service) syncFolderIncremental(ctx context.Context, session MailSession, account store.Account, fi contracts.FolderInfo, labelCache map[string]int64) (bool, error) {
	if s.actionsPending(ctx) {
		return false, errSyncDeferred
	}
	folders, err := s.st.ListFolders(ctx, account.ID)
	if err != nil {
		return false, err
	}
	var local *store.Folder
	for i := range folders {
		if folders[i].Name == fi.Name {
			local = &folders[i]
			break
		}
	}
	if local == nil || local.LastUID == 0 {
		return false, nil
	}
	info, envelopes, err := session.FetchNewEnvelopes(ctx, fi.Name, local.LastUID)
	if err != nil {
		return false, err
	}
	if info.UIDValidity != local.UIDValidity {
		return false, nil
	}
	// Если изменилось не только количество в большую сторону (удаления,
	// переносы), надёжнее полный проход.
	if int(info.NumMessages) != local.Total+len(envelopes) {
		return false, nil
	}
	if len(envelopes) == 0 {
		return true, nil
	}
	if s.actionsPending(ctx) {
		return false, errSyncDeferred
	}
	_, maxUID, _, pending, err := s.storeEnvelopes(ctx, account, local.ID, envelopes)
	if err != nil {
		return false, err
	}
	if s.actionsPending(ctx) {
		return false, errSyncDeferred
	}
	if err := s.syncEnvelopeLabels(ctx, account.ID, pending, labelCache); err != nil {
		return false, err
	}
	if err := s.fetchMissingBodies(ctx, session, fi.Name, local.ID); err != nil {
		return false, err
	}
	if err := s.st.RecalcFolderCounts(ctx, local.ID); err != nil {
		return false, err
	}
	fresh, err := s.st.GetFolder(ctx, local.ID)
	if err != nil {
		return false, err
	}
	if maxUID < local.LastUID {
		maxUID = local.LastUID
	}
	if err := s.st.UpdateFolderState(ctx, local.ID, maxUID, fresh.Total, fresh.Unread); err != nil {
		return false, err
	}
	return true, nil
}

// sameLabelSet сравнивает метки из базы с keywords с сервера.
func sameLabelSet(existing []store.Label, keywords []string) bool {
	if len(existing) != len(keywords) {
		return false
	}
	have := make(map[string]bool, len(existing))
	for _, label := range existing {
		have[label.Keyword] = true
	}
	for _, keyword := range keywords {
		if !have[keyword] {
			return false
		}
	}
	return true
}

func hasFlag(flags []string, want string) bool {
	for _, f := range flags {
		if strings.EqualFold(f, want) {
			return true
		}
	}
	return false
}
