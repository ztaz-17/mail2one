package core

import (
	"context"
	"strings"

	"mail2one/internal/messages"
)

// Search ищет письма по локальному индексу FTS5 с операторами.
func (s *Service) Search(ctx context.Context, query string, folderID int64, limit int) ([]MessageView, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if strings.TrimSpace(query) == "" {
		return []MessageView{}, nil
	}
	list, err := s.st.SearchMessagesFiltered(ctx, query, folderID, limit)
	if err != nil {
		return nil, err
	}
	return s.attachLabels(ctx, list)
}

// backfillSearch индексирует уже загруженные письма, у которых ещё нет записи
// в полнотекстовом индексе. Нужен после включения поиска на существующей базе.
func (s *Service) backfillSearch(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		list, err := s.st.ListMessagesWithoutSearch(ctx, 50)
		if err != nil {
			s.log.Error("индексация поиска", "error", err)
			return
		}
		if len(list) == 0 {
			return
		}
		for _, item := range list {
			raw, err := s.st.GetBody(ctx, item.ID)
			if err != nil {
				continue
			}
			_, bodyText, _, perr := messages.ParseForIndex(raw)
			if perr != nil {
				continue
			}
			meta, err := s.st.GetMessage(ctx, item.ID)
			if err != nil {
				continue
			}
			if err := s.st.IndexMessage(ctx, meta.ID, meta.Subject, bodyText, meta.FromName, meta.FromAddr); err != nil {
				s.log.Warn("индексация письма", "message_id", meta.ID, "error", err)
			}
		}
	}
}
