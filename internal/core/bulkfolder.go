package core

import (
	"context"
	"fmt"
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
	session, err := s.openAccountSession(ctx, folder.AccountID)
	if err != nil {
		return BulkResult{}, err
	}
	defer session.Close()
	for _, message := range messages {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if err := session.SetFlags(ctx, folder.Name, message.UID, []string{"\\Seen"}, nil); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, err.Error())
			continue
		}
		seen := true
		if err := s.st.UpdateMessageFlags(ctx, message.ID, &seen, nil); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, err.Error())
			continue
		}
		result.Updated++
	}
	_ = s.st.RecalcFolderCounts(ctx, folderID)
	if result.Updated > 0 {
		_ = s.addJournal(ctx, "action", folder.AccountID,
			fmt.Sprintf("Вся папка прочитана: %s", folder.Name), fmt.Sprintf("писем: %d", result.Updated))
	}
	if result.Failed > 0 && result.Updated == 0 {
		return result, fmt.Errorf("core: массовая операция не удалась: %s", result.Errors[0])
	}
	return result, nil
}
