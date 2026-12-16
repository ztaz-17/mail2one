package core

import (
	"context"
	"strings"

	"mail2one/internal/messages"
	"mail2one/internal/store"
)

// Версия правил извлечения текста и индексации. При смене версии индекс и
// сниппеты пересобираются из сохранённых тел писем один раз при старте.
const searchIndexVersion = "10"
const metaSearchIndexVersion = "search_index_version"

// SearchScope ограничивает поиск открытым разделом. Ровно одно из полей
// обычно задано; пустой scope ищет по всем письмам (глобально).
type SearchScope struct {
	FolderID  int64
	LabelID   int64
	VirtualID string
}

// Search ищет письма по локальному индексу FTS5 с операторами.
func (s *Service) Search(ctx context.Context, query string, folderID int64, limit int) ([]MessageView, error) {
	return s.SearchScoped(ctx, query, SearchScope{FolderID: folderID}, limit)
}

// SearchScoped ищет письма по локальному индексу в пределах открытого
// раздела: папки, метки или общей папки.
func (s *Service) SearchScoped(ctx context.Context, query string, scope SearchScope, limit int) ([]MessageView, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	if strings.TrimSpace(query) == "" {
		return []MessageView{}, nil
	}
	storeScope := store.SearchScope{FolderID: scope.FolderID, LabelID: scope.LabelID}
	if scope.VirtualID != "" {
		rules, err := s.virtualRules(ctx, scope.VirtualID)
		if err != nil {
			return nil, err
		}
		storeScope.Virtual = &rules
	}
	list, err := s.st.SearchMessagesScoped(ctx, query, storeScope, limit)
	if err != nil {
		return nil, err
	}
	return s.attachLabels(ctx, list)
}

// reindexSearch заново разбирает тела всех писем: обновляет сниппеты,
// признак вложения и очищает полнотекстовый индекс от HTML/CSS (например,
// @font-face), из-за которого свободный поиск находил лишние письма.
func (s *Service) reindexSearch(ctx context.Context) error {
	ids, err := s.st.ListMessagesWithBodies(ctx)
	if err != nil {
		return err
	}
	if err := s.st.ResetSearchIndex(ctx); err != nil {
		return err
	}
	s.log.Info("переиндексация поиска", "messages", len(ids))
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		raw, err := s.st.GetBody(ctx, id)
		if err != nil {
			continue
		}
		snippet, bodyText, hasAttach, perr := messages.ParseForIndex(raw)
		if perr != nil {
			s.log.Warn("разбор письма при переиндексации", "message_id", id, "error", perr)
			snippet, bodyText, hasAttach = "", "", false
		}
		if err := s.st.UpdateSnippet(ctx, id, snippet, hasAttach); err != nil {
			s.log.Warn("сниппет при переиндексации", "message_id", id, "error", err)
		}
		meta, err := s.st.GetMessage(ctx, id)
		if err != nil {
			continue
		}
		if err := s.st.IndexMessage(ctx, meta.ID, meta.Subject, bodyText, meta.FromName, meta.FromAddr); err != nil {
			s.log.Warn("индекс при переиндексации", "message_id", id, "error", err)
		}
	}
	if err := s.st.SetMeta(ctx, metaSearchIndexVersion, searchIndexVersion); err != nil {
		return err
	}
	s.log.Info("переиндексация поиска завершена", "messages", len(ids))
	return nil
}

// backfillSearch пересобирает индекс и сниппеты при смене правил извлечения
// текста, затем индексирует письма, у которых ещё нет записи в индексе.
func (s *Service) backfillSearch(ctx context.Context) {
	if version, _, err := s.st.GetMeta(ctx, metaSearchIndexVersion); err != nil {
		s.log.Warn("версия индекса поиска", "error", err)
	} else if strings.TrimSpace(version) != searchIndexVersion {
		if err := s.reindexSearch(ctx); err != nil {
			s.log.Warn("переиндексация поиска", "error", err)
		}
	}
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
			meta, err := s.st.GetMessage(ctx, item.ID)
			if err != nil {
				continue
			}
			bodyText := ""
			if _, text, _, perr := messages.ParseForIndex(raw); perr == nil {
				bodyText = text
			} else {
				s.log.Warn("индексация без тела", "message_id", meta.ID, "error", perr)
			}
			if err := s.st.IndexMessage(ctx, meta.ID, meta.Subject, bodyText, meta.FromName, meta.FromAddr); err != nil {
				s.log.Warn("индексация письма", "message_id", meta.ID, "error", err)
			}
		}
	}
}
