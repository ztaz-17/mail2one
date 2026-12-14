package core

import (
	"context"
	"errors"
	"fmt"
)

// ErrFolderBulkRestricted операция запрещена для этой папки.
var ErrFolderBulkRestricted = errors.New("core: операция недоступна для этой папки")

// BulkFolderAction применяет действие ко всем письмам папки:
// mark_read или empty (только Корзина и Спам).
func (s *Service) BulkFolderAction(ctx context.Context, folderID int64, action string) (BulkResult, error) {
	folder, err := s.st.GetFolder(ctx, folderID)
	if err != nil {
		return BulkResult{}, err
	}
	switch action {
	case "mark_read", "empty":
	default:
		return BulkResult{}, ErrInvalidBulkAction
	}
	if action == "empty" && folder.Role != "trash" && folder.Role != "junk" {
		return BulkResult{}, fmt.Errorf("%w: очистить можно только Корзину и Спам", ErrFolderBulkRestricted)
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
		if action == "mark_read" {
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
			continue
		}
		if err := session.DeleteMessage(ctx, folder.Name, message.UID); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, err.Error())
			continue
		}
		if err := s.st.DeleteMessage(ctx, message.ID); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, err.Error())
			continue
		}
		result.Updated++
	}
	_ = s.st.RecalcFolderCounts(ctx, folderID)
	if action == "empty" && result.Updated > 0 {
		_ = s.addJournal(ctx, "action", folder.AccountID,
			fmt.Sprintf("Папка очищена: %s", folder.Name), fmt.Sprintf("удалено писем: %d", result.Updated))
	} else if action == "mark_read" && result.Updated > 0 {
		_ = s.addJournal(ctx, "action", folder.AccountID,
			fmt.Sprintf("Вся папка прочитана: %s", folder.Name), fmt.Sprintf("писем: %d", result.Updated))
	}
	if result.Failed > 0 && result.Updated == 0 {
		return result, fmt.Errorf("core: массовая операция не удалась: %s", result.Errors[0])
	}
	return result, nil
}
