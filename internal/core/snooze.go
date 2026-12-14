package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	"mail2one/internal/store"
)

// ErrInvalidSnooze неверное время отложенности.
var ErrInvalidSnooze = errors.New("core: неверное время отложенности")

// SnoozeMessage откладывает письмо до указанного времени.
func (s *Service) SnoozeMessage(ctx context.Context, id int64, until time.Time) error {
	if until.Before(time.Now().Add(5 * time.Second)) {
		return fmt.Errorf("%w: время уже прошло", ErrInvalidSnooze)
	}
	msg, err := s.st.GetMessage(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	if err := s.st.SetSnooze(ctx, id, until); err != nil {
		return err
	}
	_ = s.addJournal(ctx, "action", msg.AccountID, "Письмо отложено", msg.Subject)
	return nil
}

// UnsnoozeMessage возвращает письмо из отложенных.
func (s *Service) UnsnoozeMessage(ctx context.Context, id int64) error {
	msg, err := s.st.GetMessage(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	if err := s.st.SetSnooze(ctx, id, time.Time{}); err != nil {
		return err
	}
	_ = s.addJournal(ctx, "action", msg.AccountID, "Письмо возвращено из отложенных", msg.Subject)
	return nil
}

// restoreSnoozed возвращает письма, время отложенности которых истекло.
func (s *Service) restoreSnoozed(ctx context.Context) {
	count, err := s.st.ClearExpiredSnoozes(ctx, time.Now())
	if err != nil {
		s.log.Error("возврат отложенных", "error", err)
		return
	}
	if count > 0 {
		_ = s.addJournal(ctx, "action", 0, "Возвращены отложенные письма", fmt.Sprintf("%d", count))
	}
}
