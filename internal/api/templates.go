package api

import (
	"net/http"

	"mail2one/internal/core"
)

type templatesPayload struct {
	Templates []core.MailTemplate `json:"templates"`
}

// handleTemplates отдаёт шаблоны писем.
func (s *Server) handleTemplates(w http.ResponseWriter, r *http.Request) error {
	list, err := s.core.Templates(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, templatesPayload{Templates: list})
	return nil
}

// handleSaveTemplates сохраняет список шаблонов.
func (s *Server) handleSaveTemplates(w http.ResponseWriter, r *http.Request) error {
	var req templatesPayload
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	list, err := s.core.SaveTemplates(r.Context(), req.Templates)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, templatesPayload{Templates: list})
	return nil
}
