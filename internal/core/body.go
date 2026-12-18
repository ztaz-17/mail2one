package core

import (
	"context"
	"errors"
	"fmt"

	"mail2one/internal/messages"
	"mail2one/internal/store"
)

// loadBody отдаёт тело письма из локальной базы, а если его ещё нет,
// догружает с сервера по требованию. Это не часть прохода синка: чтение
// открытого письма не должно ждать паузы фоновой синхронизации.
func (s *Service) loadBody(ctx context.Context, messageID int64) ([]byte, error) {
	raw, err := s.st.GetBody(ctx, messageID)
	if err == nil {
		return raw, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	msg, err := s.st.GetMessage(ctx, messageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	folder, err := s.st.GetFolder(ctx, msg.FolderID)
	if err != nil {
		return nil, err
	}
	if s.dialer == nil {
		return nil, ErrNotFound
	}
	session, err := s.openAccountSession(ctx, msg.AccountID)
	if err != nil {
		return nil, fmt.Errorf("core: тело письма %d: %w", messageID, err)
	}
	defer session.Close()
	raws, err := session.FetchRaw(ctx, folder.Name, []uint32{msg.UID})
	if err != nil {
		return nil, err
	}
	if len(raws) == 0 {
		return nil, ErrNotFound
	}
	raw = raws[0].Raw
	snippet, bodyText, hasAttach, perr := messages.ParseForIndex(raw)
	if perr != nil {
		s.log.Warn("разбор письма по требованию", "message_id", messageID, "error", perr)
	}
	if err := s.st.SetBody(ctx, msg.ID, raw, snippet, hasAttach); err != nil {
		return nil, err
	}
	if meta, merr := s.st.GetMessage(ctx, msg.ID); merr == nil {
		if perr != nil {
			bodyText = ""
		}
		if ierr := s.st.IndexMessage(ctx, meta.ID, meta.Subject, bodyText, meta.FromName, meta.FromAddr); ierr != nil {
			s.log.Warn("индекс письма по требованию", "message_id", meta.ID, "error", ierr)
		}
	}
	return raw, nil
}
