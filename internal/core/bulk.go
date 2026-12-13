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

// ErrInvalidBulkAction неизвестное массовое действие.
var ErrInvalidBulkAction = errors.New("core: неизвестное массовое действие")

const bulkLimit = 200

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
		var err error
		switch action {
		case "mark_read":
			err = s.SetMessageSeen(ctx, id, true)
		case "mark_unread":
			err = s.SetMessageSeen(ctx, id, false)
		case "star":
			err = s.SetMessageFlagged(ctx, id, true)
		case "unstar":
			err = s.SetMessageFlagged(ctx, id, false)
		case "trash":
			err = s.deleteMessage(ctx, id, false, false)
			moved = true
		case "move":
			if folderID <= 0 {
				return result, fmt.Errorf("%w: не выбрана папка", ErrInvalidBulkAction)
			}
			err = s.moveMessage(ctx, id, folderID, false)
			moved = true
		default:
			return result, ErrInvalidBulkAction
		}
		if err != nil {
			result.Failed++
			result.Errors = append(result.Errors, err.Error())
			continue
		}
		result.Updated++
	}
	if moved {
		s.TriggerSync()
	}
	_ = s.addJournal(ctx, "action", 0,
		fmt.Sprintf("Массовое действие %s: %d писем", action, result.Updated), "")
	return result, nil
}
