package api

import (
	"net/http"

	"mail2one/internal/core"
)

// handleSenderLists отдаёт чёрный и белый списки.
func (s *Server) handleSenderLists(w http.ResponseWriter, r *http.Request) error {
	cfg, err := s.core.SenderLists(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, cfg)
	return nil
}

// handleSaveSenderLists сохраняет чёрный и белый списки.
func (s *Server) handleSaveSenderLists(w http.ResponseWriter, r *http.Request) error {
	var req core.SenderListsConfig
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	cfg, err := s.core.SaveSenderLists(r.Context(), req)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, cfg)
	return nil
}
