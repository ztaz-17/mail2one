package core

import (
	"context"
	"errors"
	"fmt"
)

// BulkResult итог массового действия.
type BulkResult struct {
	Updated int      `json:"updated"`
	Failed  int      `json:"failed"`
	Errors  []string `json:"errors"`
}

// bulkMoveByRole переносит письмо в системную папку его ящика по роли.
// Для «В спам» это junk, для «Не спам» — inbox; исходная папка не хранится.
func (s *Service) bulkMoveByRole(ctx context.Context, messageID int64, role string) error {
	message, err := s.st.GetMessage(ctx, messageID)
	if err != nil {
		return err
	}
	folders, err := s.st.ListFolders(ctx, message.AccountID)
	if err != nil {
		return err
	}
	var target int64
	for _, folder := range folders {
		if folder.Role == role {
			target = folder.ID
			break
		}
	}
	if target == 0 {
		if role == "junk" {
			return fmt.Errorf("%w: в ящике нет папки спама", ErrInvalidBulkAction)
		}
		return fmt.Errorf("%w: в ящике нет папки входящих", ErrInvalidBulkAction)
	}
	if message.FolderID == target {
		return nil
	}
	return s.moveMessage(ctx, messageID, target, false)
}

// ErrInvalidBulkAction неизвестное массовое действие.
var ErrInvalidBulkAction = errors.New("core: неизвестное массовое действие")

const bulkLimit = 200

// bulkActionOne применяет одно массовое действие к одному письму.
// Возвращает true, если письмо исчезло из текущей папки (нужна синхронизация).
func (s *Service) bulkActionOne(ctx context.Context, id int64, action string, folderID int64) (bool, error) {
	switch action {
	case "mark_read":
		return false, s.SetMessageSeen(ctx, id, true)
	case "mark_unread":
		return false, s.SetMessageSeen(ctx, id, false)
	case "star":
		return false, s.SetMessageFlagged(ctx, id, true)
	case "unstar":
		return false, s.SetMessageFlagged(ctx, id, false)
	case "trash":
		return true, s.deleteMessage(ctx, id, false, false)
	case "delete_forever":
		return true, s.deleteMessage(ctx, id, true, false)
	case "move":
		if folderID <= 0 {
			return false, fmt.Errorf("%w: не выбрана папка", ErrInvalidBulkAction)
		}
		return true, s.moveMessage(ctx, id, folderID, false)
	case "spam":
		return true, s.bulkMoveByRole(ctx, id, "junk")
	case "not_spam":
		return true, s.bulkMoveByRole(ctx, id, "inbox")
	case "label_add":
		if folderID <= 0 {
			return false, fmt.Errorf("%w: не выбрана метка", ErrInvalidBulkAction)
		}
		return false, s.AddMessageLabels(ctx, id, []int64{folderID})
	case "label_remove":
		if folderID <= 0 {
			return false, fmt.Errorf("%w: не выбрана метка", ErrInvalidBulkAction)
		}
		return false, s.RemoveMessageLabels(ctx, id, []int64{folderID})
	default:
		return false, ErrInvalidBulkAction
	}
}

// BulkAction применяет действие к набору писем.
func (s *Service) BulkAction(ctx context.Context, ids []int64, action string, folderID int64) (BulkResult, error) {
	if len(ids) == 0 {
		return BulkResult{}, nil
	}
	if len(ids) > bulkLimit {
		ids = ids[:bulkLimit]
	}
	result := BulkResult{}
	moved := false
	for _, id := range ids {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		changed, err := s.bulkActionOne(ctx, id, action, folderID)
		if err != nil {
			if errors.Is(err, ErrInvalidBulkAction) {
				return result, err
			}
			result.Failed++
			result.Errors = append(result.Errors, err.Error())
			continue
		}
		if changed {
			moved = true
		}
		result.Updated++
	}
	if moved {
		if action == "move" {
			// Перенос в конкретную папку: обновляем только её, а не все ящики.
			if target, err := s.st.GetFolder(ctx, folderID); err == nil {
				s.TriggerFolderSync(target.AccountID, target.Name)
			} else {
				s.TriggerSync()
			}
		} else {
			s.TriggerSync()
		}
	}
	_ = s.addJournal(ctx, "action", 0,
		fmt.Sprintf("Массовое действие %s: %d писем", action, result.Updated), "")
	return result, nil
}
