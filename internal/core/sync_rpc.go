package core

import (
	"context"
	"fmt"

	"mail2one/internal/contracts"
	"mail2one/internal/messages"
	"mail2one/internal/store"
)

// SyncPlan отдаёт sync-процессу ящики, расшифрованные настройки и локальное
// состояние папок. Сам sync в SQLite не смотрит.
func (s *Service) SyncPlan(ctx context.Context) (contracts.SyncPlan, error) {
	plan := contracts.SyncPlan{}
	if count, err := s.st.ActionCount(ctx); err == nil {
		plan.PendingActions = count
	}
	accounts, err := s.st.ListAccounts(ctx)
	if err != nil {
		return plan, err
	}
	for _, a := range accounts {
		if !a.Enabled {
			continue
		}
		cfg, err := s.accountConfig(ctx, a)
		if err != nil {
			return plan, err
		}
		folders, err := s.st.ListFolders(ctx, a.ID)
		if err != nil {
			return plan, err
		}
		item := contracts.SyncPlanAccount{ID: a.ID, Email: a.Email, Config: cfg}
		for _, f := range folders {
			item.Folders = append(item.Folders, contracts.SyncPlanFolder{
				Name: f.Name, UIDValidity: f.UIDValidity, LastUID: f.LastUID,
				Total: f.Total, Unread: f.Unread,
			})
		}
		plan.Accounts = append(plan.Accounts, item)
	}
	return plan, nil
}

// ApplySyncFolder применяет к локальной базе результат IMAP-обхода папки:
// заголовки, метки, удаление пропавших (для полного прохода), счётчики и
// список писем, у которых ещё нет тела.
func (s *Service) ApplySyncFolder(ctx context.Context, req contracts.SyncFolderRequest) (contracts.SyncFolderResponse, error) {
	if s.actionsPending(ctx) {
		return contracts.SyncFolderResponse{}, ErrSyncDeferred
	}
	account, err := s.st.GetAccount(ctx, req.AccountID)
	if err != nil {
		return contracts.SyncFolderResponse{}, err
	}
	if !account.Enabled {
		return contracts.SyncFolderResponse{}, fmt.Errorf("%w: ящик выключен", ErrAccountInvalid)
	}
	uidValidity := req.UIDValidity
	if uidValidity == 0 {
		uidValidity = req.Folder.UIDValidity
	}
	folderID, err := s.st.UpsertFolder(ctx, store.Folder{
		AccountID:   account.ID,
		Name:        req.Folder.Name,
		Delimiter:   string(req.Folder.Delimiter),
		Role:        req.Folder.Role,
		UIDValidity: uidValidity,
	})
	if err != nil {
		return contracts.SyncFolderResponse{}, err
	}
	labels, err := s.st.ListLabels(ctx)
	if err != nil {
		return contracts.SyncFolderResponse{}, err
	}
	labelCache := make(map[string]int64, len(labels))
	for _, l := range labels {
		labelCache[l.Keyword] = l.ID
	}
	if s.actionsPending(ctx) {
		return contracts.SyncFolderResponse{}, ErrSyncDeferred
	}
	_, maxUID, serverUIDs, pending, err := s.storeEnvelopes(ctx, account, folderID, req.Envelopes)
	if err != nil {
		return contracts.SyncFolderResponse{}, err
	}
	if s.actionsPending(ctx) {
		return contracts.SyncFolderResponse{}, ErrSyncDeferred
	}
	if err := s.syncEnvelopeLabels(ctx, account.ID, pending, labelCache); err != nil {
		return contracts.SyncFolderResponse{}, err
	}
	// Полный проход убирает локальные письма, пропавшие с сервера; при
	// инкрементальном не трогаем ничего, кроме новых UID.
	if req.Full {
		localUIDs, err := s.st.ListFolderUIDs(ctx, folderID)
		if err != nil {
			return contracts.SyncFolderResponse{}, err
		}
		for uid, localID := range localUIDs {
			if !serverUIDs[uid] {
				if err := s.st.DeleteMessage(ctx, localID); err != nil {
					s.log.Warn("удаление локальной копии", "message_id", localID, "error", err)
				}
			}
		}
		if err := s.st.RecalcFolderCounts(ctx, folderID); err != nil {
			return contracts.SyncFolderResponse{}, err
		}
	}
	fresh, err := s.st.GetFolder(ctx, folderID)
	if err != nil {
		return contracts.SyncFolderResponse{}, err
	}
	if maxUID < fresh.LastUID {
		maxUID = fresh.LastUID
	}
	if err := s.st.UpdateFolderState(ctx, folderID, maxUID, fresh.Total, fresh.Unread); err != nil {
		return contracts.SyncFolderResponse{}, err
	}
	missing, err := s.missingBodyUIDs(ctx, folderID)
	if err != nil {
		return contracts.SyncFolderResponse{}, err
	}
	if req.Incremental {
		s.BroadcastEvent("mail")
	}
	return contracts.SyncFolderResponse{FolderID: folderID, MissingBodies: missing}, nil
}

// ApplySyncBodies сохраняет сырые письма, скачанные sync-процессом, и отдаёт
// остаток писем без тела (чтобы sync догрузил следующую пачку).
func (s *Service) ApplySyncBodies(ctx context.Context, req contracts.SyncBodiesRequest) (contracts.SyncBodiesResponse, error) {
	if req.FolderID == 0 {
		return contracts.SyncBodiesResponse{}, fmt.Errorf("core: не указана папка для тел")
	}
	folder, err := s.st.GetFolder(ctx, req.FolderID)
	if err != nil {
		return contracts.SyncBodiesResponse{}, err
	}
	if folder.AccountID != req.AccountID {
		return contracts.SyncBodiesResponse{}, fmt.Errorf("core: папка не того ящика")
	}
	uids, err := s.st.ListFolderUIDs(ctx, req.FolderID)
	if err != nil {
		return contracts.SyncBodiesResponse{}, err
	}
	for _, raw := range req.Raws {
		messageID, ok := uids[raw.UID]
		if !ok {
			continue
		}
		snippet, bodyText, hasAttach, perr := messages.ParseForIndex(raw.Raw)
		if perr != nil {
			s.log.Warn("разбор письма для списка", "uid", raw.UID, "error", perr)
		}
		if err := s.st.SetBody(ctx, messageID, raw.Raw, snippet, hasAttach); err != nil {
			return contracts.SyncBodiesResponse{}, err
		}
		if meta, merr := s.st.GetMessage(ctx, messageID); merr == nil {
			if perr != nil {
				bodyText = ""
			}
			if err := s.st.IndexMessage(ctx, meta.ID, meta.Subject, bodyText, meta.FromName, meta.FromAddr); err != nil {
				s.log.Warn("индекс письма", "message_id", meta.ID, "error", err)
			}
		}
	}
	missing, err := s.missingBodyUIDs(ctx, req.FolderID)
	if err != nil {
		return contracts.SyncBodiesResponse{}, err
	}
	return contracts.SyncBodiesResponse{MissingBodies: missing}, nil
}

func (s *Service) missingBodyUIDs(ctx context.Context, folderID int64) ([]uint32, error) {
	list, err := s.st.ListMissingBodies(ctx, folderID, 500)
	if err != nil {
		return nil, err
	}
	out := make([]uint32, 0, len(list))
	for _, m := range list {
		out = append(out, m.UID)
	}
	return out, nil
}

// FinishSync завершает проход: журнал по ящикам, правила, автоответчик,
// напоминания и событие sync для интерфейса.
func (s *Service) FinishSync(ctx context.Context, req contracts.SyncFinishRequest) {
	for _, item := range req.Accounts {
		if item.Error != "" {
			_ = s.addJournal(ctx, journalSyncKind, item.ID, "Ошибка синхронизации "+item.Email, item.Error)
			s.log.Error("синхронизация ящика", "account", item.Email, "error", item.Error)
			continue
		}
		_ = s.addJournal(ctx, journalSyncKind, item.ID, "Синхронизация завершена: "+item.Email, "все папки прочитаны")
	}
	s.finishSync(ctx)
}

// SetSyncState обновляет состояние синхронизации, которое отдаёт web.
func (s *Service) SetSyncState(state contracts.SyncState) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	s.syncState = SyncStatus{
		Running: state.Running, LastAt: state.LastAt,
		LastError: state.LastError, Progress: state.Progress,
	}
}
