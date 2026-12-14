package api

import (
	"net/http"

	"mail2one/internal/core"
)

type bulkRequest struct {
	IDs      []int64 `json:"ids"`
	Action   string  `json:"action"`
	FolderID int64   `json:"folder_id"`
}

// handleBulkMessageAction применяет действие к набору писем.
func (s *Server) handleBulkMessageAction(w http.ResponseWriter, r *http.Request) error {
	var req bulkRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	result, err := s.core.BulkAction(r.Context(), req.IDs, req.Action, req.FolderID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

var _ = core.ErrInvalidBulkAction

type folderBulkRequest struct {
	Action string `json:"action"`
}

// handleBulkFolderAction применяет действие ко всем письмам папки.
func (s *Server) handleBulkFolderAction(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id папки")
	}
	var req folderBulkRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	result, err := s.core.BulkFolderAction(r.Context(), id, req.Action)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}
