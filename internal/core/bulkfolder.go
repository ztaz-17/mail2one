package core

import (
	"context"
	"fmt"

	"mail2one/internal/contracts"
)

// BulkFolderAction применяет действие ко всем письмам папки. Сейчас это
// только «Отметить всё прочитанным»: удаление писем идёт через обычное
// действие «Удалить» по правилу «в Корзину / из Корзины навсегда».
func (s *Service) BulkFolderAction(ctx context.Context, folderID int64, action string) (BulkResult, error) {
	folder, err := s.st.GetFolder(ctx, folderID)
	if err != nil {
		return BulkResult{}, err
	}
	if action != "mark_read" {
		return BulkResult{}, ErrInvalidBulkAction
	}
	messages, err := s.st.ListFolderMessages(ctx, folderID, 1000)
	if err != nil {
		return BulkResult{}, err
	}
	result := BulkResult{}
	if len(messages) == 0 {
		return result, nil
	}
	uids := make([]uint32, 0, len(messages))
	for _, message := range messages {
		uids = append(uids, message.UID)
	}
	if err := s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.enqueueAction(tx, folder.AccountID, contracts.ActionJob{
			Kind: contracts.ActionFlags, Folder: folder.Name, UIDs: uids, Add: []string{"\\Seen"},
		}); err != nil {
			return err
		}
		seen := true
		for _, message := range messages {
			if err := s.st.UpdateMessageFlags(tx, message.ID, &seen, nil); err != nil {
				return err
			}
		}
		result.Updated = len(messages)
		if err := s.st.RecalcFolderCounts(tx, folderID); err != nil {
			return err
		}
		if err := s.addJournal(tx, "action", folder.AccountID,
			fmt.Sprintf("Вся папка прочитана: %s", folder.Name), fmt.Sprintf("писем: %d", result.Updated)); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	}); err != nil {
		return BulkResult{}, err
	}
	return result, nil
}
