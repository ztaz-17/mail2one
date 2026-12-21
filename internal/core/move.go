package core

import (
	"context"
	"errors"
	"fmt"

	"mail2one/internal/contracts"
	"mail2one/internal/store"
)

// Ошибки операций с папками.
var (
	ErrConflict   = errors.New("core: конфликт на сервере")
	ErrSameFolder = errors.New("core: письмо уже в этой папке")
)

// MoveMessage переносит письмо в другую папку того же ящика.
func (s *Service) MoveMessage(ctx context.Context, messageID, targetFolderID int64) error {
	return s.moveMessage(ctx, messageID, targetFolderID, true)
}

func (s *Service) moveMessage(ctx context.Context, messageID, targetFolderID int64, triggerSync bool) error {
	message, err := s.st.GetMessage(ctx, messageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	source, err := s.st.GetFolder(ctx, message.FolderID)
	if err != nil {
		return err
	}
	target, err := s.st.GetFolder(ctx, targetFolderID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	if source.ID == target.ID {
		return ErrSameFolder
	}
	if source.AccountID != target.AccountID {
		if err := s.moveMessageAcrossAccounts(ctx, message, source, target); err != nil {
			return err
		}
		_ = s.st.RecalcFolderCounts(ctx, message.FolderID)
		_ = s.addJournal(ctx, "action", message.AccountID,
			"Письмо перемещено в другой ящик: "+target.Name, message.Subject)
		if triggerSync {
			// Целевая папка догонит новое письмо инкрементально; полный обход
			// всех ящиков для одного переноса не нужен.
			s.TriggerFolderSync(target.AccountID, target.Name)
		}
		return nil
	}
	// Локальная запись, очередь и хук коммитятся одной транзакцией:
	// HTTP-ответ не ждёт IMAP, а падение не оставит полуприменённое состояние.
	return s.st.WithTx(ctx, func(tx context.Context) error {
		if source.Role == "drafts" {
			if derr := s.dropDraftStateTx(tx, message, source.Name); derr != nil {
				return derr
			}
		}
		if err := s.enqueueAction(tx, message.AccountID, contracts.ActionJob{
			Kind: contracts.ActionMove, Folder: source.Name, UID: message.UID,
			Target: target.Name, MessageID: message.MessageID,
		}); err != nil {
			return err
		}
		if err := s.st.DeleteMessage(tx, message.ID); err != nil {
			return err
		}
		if err := s.st.RecalcFolderCounts(tx, message.FolderID); err != nil {
			return err
		}
		unreadDelta := 0
		if !message.Seen {
			unreadDelta = 1
		}
		if err := s.st.AdjustFolderCounts(tx, target.ID, 1, unreadDelta); err != nil {
			return err
		}
		if err := s.addJournal(tx, "action", message.AccountID,
			"Письмо перемещено в "+target.Name, message.Subject); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
}

// moveMessageAcrossAccounts переносит письмо в папку другого ящика: кладёт
// исходное письмо через APPEND в целевой ящик и удаляет из исходного.
// Стандартные флаги сохраняются; метки исходного ящика не переносятся,
// потому что это отдельные метки другого ящика.
func (s *Service) moveMessageAcrossAccounts(ctx context.Context, message store.Message, source, target store.Folder) error {
	sourceSession, err := s.openAccountSession(ctx, message.AccountID)
	if err != nil {
		return err
	}
	defer sourceSession.Close()

	raw, err := s.st.GetBody(ctx, message.ID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		raws, ferr := sourceSession.FetchRaw(ctx, source.Name, []uint32{message.UID})
		if ferr != nil {
			return ferr
		}
		if len(raws) == 0 {
			return ErrNotFound
		}
		raw = raws[0].Raw
	}

	targetSession, err := s.openAccountSession(ctx, target.AccountID)
	if err != nil {
		return err
	}
	defer targetSession.Close()

	flags := make([]string, 0, 4)
	if message.Seen {
		flags = append(flags, "\\Seen")
	}
	if message.Flagged {
		flags = append(flags, "\\Flagged")
	}
	if message.Answered {
		flags = append(flags, "\\Answered")
	}
	if message.Draft {
		flags = append(flags, "\\Draft")
	}
	if err := targetSession.Append(ctx, target.Name, raw, flags); err != nil {
		return err
	}
	if err := sourceSession.DeleteMessage(ctx, source.Name, message.UID); err != nil {
		if errors.Is(err, contracts.ErrConflict) {
			return ErrConflict
		}
		return err
	}
	if err := s.st.DeleteMessage(ctx, message.ID); err != nil {
		return err
	}
	if source.Role == "drafts" {
		// Серверную копию уже перенесли через APPEND: ключевые слова не
		// переносятся, поэтому чистим только локальное состояние.
		if derr := s.dropDraftState(ctx, message, ""); derr != nil {
			return derr
		}
	}
	return nil
}

// DeleteMessage удаляет письмо по единому правилу: если оно уже в Корзине,
// стирает навсегда, иначе перемещает в Корзину.
func (s *Service) DeleteMessage(ctx context.Context, messageID int64) error {
	return s.deleteMessage(ctx, messageID, true)
}

func (s *Service) deleteMessage(ctx context.Context, messageID int64, triggerSync bool) error {
	message, err := s.st.GetMessage(ctx, messageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	source, err := s.st.GetFolder(ctx, message.FolderID)
	if err != nil {
		return err
	}
	if source.Role == "trash" {
		return s.st.WithTx(ctx, func(tx context.Context) error {
			if source.Role == "trash" {
				if derr := s.dropDraftStateTx(tx, message, ""); derr != nil {
					return derr
				}
			}
			if err := s.enqueueAction(tx, message.AccountID, contracts.ActionJob{
				Kind: contracts.ActionDelete, Folder: source.Name, UID: message.UID,
			}); err != nil {
				return err
			}
			if err := s.st.DeleteMessage(tx, message.ID); err != nil {
				return err
			}
			if err := s.st.RecalcFolderCounts(tx, message.FolderID); err != nil {
				return err
			}
			if err := s.addJournal(tx, "action", message.AccountID, "Письмо удалено навсегда", message.Subject); err != nil {
				return err
			}
			s.BroadcastEventCtx(tx, "mail")
			return nil
		})
	}

	trash, err := s.trashFolder(ctx, message.AccountID)
	if err != nil {
		return err
	}
	return s.st.WithTx(ctx, func(tx context.Context) error {
		if source.Role == "drafts" {
			if derr := s.dropDraftStateTx(tx, message, source.Name); derr != nil {
				return derr
			}
		}
		if err := s.enqueueAction(tx, message.AccountID, contracts.ActionJob{
			Kind: contracts.ActionMove, Folder: source.Name, UID: message.UID,
			Target: trash.Name, MessageID: message.MessageID,
		}); err != nil {
			return err
		}
		if err := s.st.DeleteMessage(tx, message.ID); err != nil {
			return err
		}
		if err := s.st.RecalcFolderCounts(tx, message.FolderID); err != nil {
			return err
		}
		unreadDelta := 0
		if !message.Seen {
			unreadDelta = 1
		}
		if err := s.st.AdjustFolderCounts(tx, trash.ID, 1, unreadDelta); err != nil {
			return err
		}
		if err := s.addJournal(tx, "action", message.AccountID, "Письмо перемещено в Корзину", message.Subject); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
}

// trashFolder находит Корзину ящика.
func (s *Service) trashFolder(ctx context.Context, accountID int64) (store.Folder, error) {
	folders, err := s.st.ListFolders(ctx, accountID)
	if err != nil {
		return store.Folder{}, err
	}
	for _, folder := range folders {
		if folder.Role == "trash" {
			return folder, nil
		}
	}
	return store.Folder{}, fmt.Errorf("core: у ящика нет папки Корзина")
}
