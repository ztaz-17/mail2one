package api

import (
	"net/http"

	"mail2one/internal/core"
)

// handleAutoresponder отдаёт настройки автоответчика.
func (s *Server) handleAutoresponder(w http.ResponseWriter, r *http.Request) error {
	cfg, err := s.core.Autoresponder(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, cfg)
	return nil
}

// handleSaveAutoresponder сохраняет настройки автоответчика.
func (s *Server) handleSaveAutoresponder(w http.ResponseWriter, r *http.Request) error {
	var req core.AutoresponderConfig
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	cfg, err := s.core.SaveAutoresponder(r.Context(), req)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, cfg)
	return nil
}
