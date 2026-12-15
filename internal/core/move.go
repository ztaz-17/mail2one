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
	ErrConflict     = errors.New("core: конфликт на сервере")
	ErrSameFolder   = errors.New("core: письмо уже в этой папке")
	ErrNotInTrash   = errors.New("core: сначала переместите письмо в Корзину")
	ErrAlreadyTrash = errors.New("core: письмо уже в Корзине")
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
	if source.AccountID != target.AccountID {
		return fmt.Errorf("core: папки разных ящиков")
	}
	if source.ID == target.ID {
		return ErrSameFolder
	}
	session, err := s.openAccountSession(ctx, message.AccountID)
	if err != nil {
		return err
	}
	defer session.Close()
	if err := session.MoveMessage(ctx, source.Name, target.Name, message.UID, message.MessageID); err != nil {
		if errors.Is(err, contracts.ErrConflict) {
			return ErrConflict
		}
		return err
	}
	if err := s.st.DeleteMessage(ctx, message.ID); err != nil {
		return err
	}
	// Исходная папка должна сразу потерять письмо в дереве; целевая
	// доберёт его при синхронизации.
	_ = s.st.RecalcFolderCounts(ctx, message.FolderID)
	_ = s.addJournal(ctx, "action", message.AccountID,
		"Письмо перемещено в "+target.Name, message.Subject)
	if triggerSync {
		s.TriggerSync()
	}
	return nil
}

// DeleteMessage удаляет письмо. permanent=false отправляет в Корзину,
// permanent=true стирает из Корзины безвозвратно.
func (s *Service) DeleteMessage(ctx context.Context, messageID int64, permanent bool) error {
	return s.deleteMessage(ctx, messageID, permanent, true)
}

func (s *Service) deleteMessage(ctx context.Context, messageID int64, permanent bool, triggerSync bool) error {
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
	session, err := s.openAccountSession(ctx, message.AccountID)
	if err != nil {
		return err
	}
	defer session.Close()

	if !permanent {
		if source.Role == "trash" {
			return ErrAlreadyTrash
		}
		trash, err := s.trashFolder(ctx, message.AccountID)
		if err != nil {
			return err
		}
		if err := session.MoveMessage(ctx, source.Name, trash.Name, message.UID, message.MessageID); err != nil {
			if errors.Is(err, contracts.ErrConflict) {
				return ErrConflict
			}
			return err
		}
		if err := s.st.DeleteMessage(ctx, message.ID); err != nil {
			return err
		}
		_ = s.st.RecalcFolderCounts(ctx, message.FolderID)
		_ = s.addJournal(ctx, "action", message.AccountID, "Письмо перемещено в Корзину", message.Subject)
		if triggerSync {
			s.TriggerSync()
		}
		return nil
	}

	if source.Role != "trash" {
		return ErrNotInTrash
	}
	if err := session.DeleteMessage(ctx, source.Name, message.UID); err != nil {
		if errors.Is(err, contracts.ErrConflict) {
			return ErrConflict
		}
		return err
	}
	if err := s.st.DeleteMessage(ctx, message.ID); err != nil {
		return err
	}
	_ = s.st.RecalcFolderCounts(ctx, message.FolderID)
	_ = s.addJournal(ctx, "action", message.AccountID, "Письмо удалено навсегда", message.Subject)
	if triggerSync {
		s.TriggerSync()
	}
	return nil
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
