package api

import (
	"net/http"
)

type moveRequest struct {
	FolderID int64 `json:"folder_id"`
}

// handleMoveMessage переносит письмо в другую папку.
func (s *Server) handleMoveMessage(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id письма")
	}
	var req moveRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if req.FolderID == 0 {
		return badRequest("не указана папка")
	}
	if err := s.core.MoveMessage(r.Context(), id, req.FolderID); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleDeleteMessage отправляет письмо в Корзину или удаляет навсегда.
func (s *Server) handleDeleteMessage(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id письма")
	}
	permanent := r.URL.Query().Get("permanent") == "1" || r.URL.Query().Get("permanent") == "true"
	if err := s.core.DeleteMessage(r.Context(), id, permanent); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "permanent": permanent})
	return nil
}
