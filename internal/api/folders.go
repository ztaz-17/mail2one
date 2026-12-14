package api

import (
	"net/http"
)

type folderCreateRequest struct {
	AccountID int64  `json:"account_id"`
	Name      string `json:"name"`
}

// handleCreateFolder создаёт папку на сервере.
func (s *Server) handleCreateFolder(w http.ResponseWriter, r *http.Request) error {
	var req folderCreateRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := s.core.CreateFolder(r.Context(), req.AccountID, req.Name); err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true})
	return nil
}

type folderRenameRequest struct {
	Name string `json:"name"`
}

// handleRenameFolder переименовывает несистемную папку.
func (s *Server) handleRenameFolder(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id папки")
	}
	var req folderRenameRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := s.core.RenameFolder(r.Context(), id, req.Name); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleDeleteFolder удаляет несистемную папку; непустую только с nonempty=1.
func (s *Server) handleDeleteFolder(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id папки")
	}
	allowNonEmpty := r.URL.Query().Get("nonempty") == "1"
	if err := s.core.DeleteFolder(r.Context(), id, allowNonEmpty); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

type folderRoleRequest struct {
	Role string `json:"role"`
}

// handleFolderRole назначает роль папке вручную.
func (s *Server) handleFolderRole(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id папки")
	}
	var req folderRoleRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := s.core.SetFolderRole(r.Context(), id, req.Role); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}
