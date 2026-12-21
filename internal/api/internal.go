package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"mail2one/internal/contracts"
	"mail2one/internal/core"
)

// internalWrap обрабатывает ошибки внутреннего API для sync-процесса.
// Отличается от публичного fail: deferred - штатная ситуация (409), а не 500.
func (s *Server) internalWrap(fn handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := fn(w, r); err != nil {
			s.internalFail(w, err)
		}
	}
}

func (s *Server) internalFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, core.ErrSyncDeferred):
		writeError(w, http.StatusConflict, "sync.deferred", err.Error())
	case errors.Is(err, core.ErrLocked):
		writeError(w, http.StatusLocked, "auth.locked", err.Error())
	case errors.Is(err, core.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	default:
		s.logger.Error("внутренний API", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	}
}

func (s *Server) handleInternalSyncPlan(w http.ResponseWriter, r *http.Request) error {
	plan, err := s.core.SyncPlan(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, plan)
	return nil
}

func (s *Server) handleInternalSyncFolder(w http.ResponseWriter, r *http.Request) error {
	var req contracts.SyncFolderRequest
	if err := decodeJSONLimit(r, &req, 64<<20); err != nil {
		return err
	}
	resp, err := s.core.ApplySyncFolder(r.Context(), req)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, resp)
	return nil
}

func (s *Server) handleInternalSyncBodies(w http.ResponseWriter, r *http.Request) error {
	var req contracts.SyncBodiesRequest
	if err := decodeJSONLimit(r, &req, 128<<20); err != nil {
		return err
	}
	resp, err := s.core.ApplySyncBodies(r.Context(), req)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, resp)
	return nil
}

func (s *Server) handleInternalSyncFinish(w http.ResponseWriter, r *http.Request) error {
	var req contracts.SyncFinishRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	s.core.FinishSync(r.Context(), req)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

func (s *Server) handleInternalSyncState(w http.ResponseWriter, r *http.Request) error {
	var state contracts.SyncState
	if err := decodeJSON(r, &state); err != nil {
		return err
	}
	s.core.SetSyncState(state)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

func (s *Server) handleInternalAccountConfig(w http.ResponseWriter, r *http.Request) error {
	id, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil {
		return badRequest("неверный id ящика")
	}
	cfg, err := s.core.AccountConfig(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, cfg)
	return nil
}

func (s *Server) handleInternalActionsNext(w http.ResponseWriter, r *http.Request) error {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	jobs, err := s.core.NextActions(r.Context(), limit)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, jobs)
	return nil
}

func (s *Server) handleInternalActionsComplete(w http.ResponseWriter, r *http.Request) error {
	var job contracts.ActionJob
	if err := decodeJSON(r, &job); err != nil {
		return err
	}
	if err := s.core.CompleteAction(r.Context(), job); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

func (s *Server) handleInternalActionsFail(w http.ResponseWriter, r *http.Request) error {
	var req contracts.ActionFailRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := s.core.FailAction(r.Context(), req.Job, errors.New(req.Error), req.Permanent); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

func (s *Server) handleInternalLabelsLocalOnly(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		AccountID int64 `json:"account_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	s.core.MarkLabelsLocalOnly(r.Context(), req.AccountID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}
