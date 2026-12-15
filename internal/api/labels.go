package api

import (
	"net/http"
	"strconv"

	"mail2one/internal/core"
)

// handleLabels отдаёт все метки.
func (s *Server) handleLabels(w http.ResponseWriter, r *http.Request) error {
	labels, err := s.core.Labels(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"labels": labels})
	return nil
}

type labelCreateRequest struct {
	Name    string `json:"name"`
	Keyword string `json:"keyword"`
	Color   string `json:"color"`
}

// handleCreateLabel создаёт метку.
func (s *Server) handleCreateLabel(w http.ResponseWriter, r *http.Request) error {
	var req labelCreateRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	label, err := s.core.CreateLabel(r.Context(), req.Name, req.Keyword, req.Color)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, label)
	return nil
}

type labelColorRequest struct {
	Color string  `json:"color"`
	Name  *string `json:"name"`
}

// handleUpdateLabelColor меняет цвет метки.
func (s *Server) handleUpdateLabelColor(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id метки")
	}
	var req labelColorRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if req.Name != nil {
		if err := s.core.UpdateLabelName(r.Context(), id, *req.Name); err != nil {
			return err
		}
	}
	if req.Color != "" {
		if err := s.core.UpdateLabelColor(r.Context(), id, req.Color); err != nil {
			return err
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleLabelMessages отдаёт письма с меткой из всех папок.
func (s *Server) handleLabelMessages(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id метки")
	}
	beforeID, _ := parseInt64(r.URL.Query().Get("before_id"))
	beforeDate, _ := parseInt64(r.URL.Query().Get("before_date"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.core.LabelMessages(r.Context(), id, beforeDate, beforeID, limit)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": list})
	return nil
}

type flagsRequest struct {
	Seen    *bool `json:"seen"`
	Flagged *bool `json:"flagged"`
}

// handleMessageFlags ставит и снимает прочитано и звёздочку.
func (s *Server) handleMessageFlags(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id письма")
	}
	var req flagsRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if req.Seen != nil {
		if err := s.core.SetMessageSeen(r.Context(), id, *req.Seen); err != nil {
			return err
		}
	}
	if req.Flagged != nil {
		if err := s.core.SetMessageFlagged(r.Context(), id, *req.Flagged); err != nil {
			return err
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

type messageLabelsRequest struct {
	Add    []int64 `json:"add"`
	Remove []int64 `json:"remove"`
}

// handleMessageLabels вешает и снимает метки у письма.
func (s *Server) handleMessageLabels(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id письма")
	}
	var req messageLabelsRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := s.core.AddMessageLabels(r.Context(), id, req.Add); err != nil {
		return err
	}
	if err := s.core.RemoveMessageLabels(r.Context(), id, req.Remove); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleDeleteLabel удаляет метку и снимает keyword с писем.
func (s *Server) handleDeleteLabel(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id метки")
	}
	if err := s.core.DeleteLabel(r.Context(), id); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

var _ = core.ErrLabelExists
