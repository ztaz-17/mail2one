package core

import (
	"context"
	"time"
)

// JournalEntryView запись журнала для интерфейса.
type JournalEntryView struct {
	ID        int64     `json:"id"`
	At        time.Time `json:"at"`
	Kind      string    `json:"kind"`
	AccountID int64     `json:"account_id"`
	Message   string    `json:"message"`
	Detail    string    `json:"detail"`
}

// addJournal пишет запись в журнал, не ломая основную операцию.
func (s *Service) addJournal(ctx context.Context, kind string, accountID int64, message, detail string) error {
	if err := s.st.AddJournal(ctx, kind, accountID, message, detail); err != nil {
		s.log.Error("журнал", "error", err)
		return err
	}
	return nil
}

// Journal отдаёт последние записи журнала.
func (s *Service) Journal(ctx context.Context, kind string, limit int) ([]JournalEntryView, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	list, err := s.st.ListJournal(ctx, kind, limit)
	if err != nil {
		return nil, err
	}
	out := make([]JournalEntryView, 0, len(list))
	for _, e := range list {
		out = append(out, JournalEntryView{
			ID: e.ID, At: e.At, Kind: e.Kind, AccountID: e.AccountID,
			Message: e.Message, Detail: e.Detail,
		})
	}
	return out, nil
}

// trimJournal держит журнал в разумных пределах.
func (s *Service) trimJournal(ctx context.Context) {
	if err := s.st.TrimJournal(ctx, 5000); err != nil {
		s.log.Error("обрезка журнала", "error", err)
	}
}

// ClearJournal очищает журнал событий (все записи).
func (s *Service) ClearJournal(ctx context.Context) (int64, error) {
	return s.st.ClearJournal(ctx)
}
