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

// StartBackground запускает начальную синхронизацию, периодический досмотр
// Останавливается по отмене контекста.
func (s *Service) StartBackground(ctx context.Context) {
	s.StartOutboxWorker(ctx)
	s.startIdleLoop(ctx)
	go func() {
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
func (s *Service) TriggerSync() {
	go s.runSync(context.Background())
}

// TriggerAccountSync запускает синхронизацию одного ящика. Если в этот момент
// идёт общая синхронизация, несколько раз пробует дождаться её конца.
func (s *Service) TriggerAccountSync(id int64) {
	go func() {
		for attempt := 0; attempt < 10; attempt++ {
			err := s.SyncAccountNow(context.Background(), id)
			if err == nil || !errors.Is(err, ErrSyncRunning) {
				return
			}
			time.Sleep(3 * time.Second)
		}
	}()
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
	s.trimJournal(ctx)
	// Новые письма сразу проходят через включённые правила и автоответчик.
	s.ApplyEnabledRules(ctx)
	s.processAutoresponder(ctx)
	s.processSenderLists(ctx)
	s.resolveAwaitingReplies(ctx)
	s.BroadcastEvent("sync")
}

func (s *Service) syncAccount(ctx context.Context, account store.Account) error {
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
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.setSyncState(func(st *SyncStatus) {
			st.Progress = account.Email + ": " + fi.Name
		})
		if err := s.syncFolder(ctx, session, account, fi, labelCache); err != nil {
			_ = s.addJournal(ctx, journalSyncKind, account.ID,
				"Ошибка папки "+fi.Name, err.Error())
			s.log.Error("синхронизация папки", "folder", fi.Name, "error", err)
		}
	}
	return nil
}

func (s *Service) syncFolder(ctx context.Context, session MailSession, account store.Account, fi contracts.FolderInfo, labelCache map[string]int64) error {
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

	unread := 0
	maxUID := uint32(0)
	serverUIDs := make(map[uint32]bool, len(envelopes))
	type pendingLabels struct {
		id       int64
		keywords []string
	}
	pending := make([]pendingLabels, 0, len(envelopes))
	for _, e := range envelopes {
		serverUIDs[e.UID] = true
		seen := hasFlag(e.Flags, "\\Seen")
		if !seen {
			unread++
		}
		if e.UID > maxUID {
			maxUID = e.UID
		}
		messageID, err := s.st.UpsertMessage(ctx, store.Message{
			AccountID:  account.ID,
			FolderID:   folderID,
			UID:        e.UID,
			MessageID:  e.MessageID,
			Subject:    e.Subject,
			FromName:   e.FromName,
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
		if err != nil {
			return err
		}
		// Пишем в pending все письма: так снимаются метки, убранные на сервере.
		pending = append(pending, pendingLabels{id: messageID, keywords: labelKeywords(e.Flags)})
	}

	// Метки переписываем, только если набор keywords на сервере изменился.
	if len(pending) > 0 {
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

	// Догружаем тела писем, которых ещё нет в локальной копии.
	for {
		missing, err := s.st.ListMissingBodies(ctx, folderID, 20)
		if err != nil {
			return err
		}
		if len(missing) == 0 {
			break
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
		raws, err := session.FetchRaw(ctx, fi.Name, uids)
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

	if err := s.st.RecalcFolderCounts(ctx, folderID); err != nil {
		return err
	}
	if err := s.st.UpdateFolderState(ctx, folderID, maxUID, len(envelopes), unread); err != nil {
		return err
	}
	return nil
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
