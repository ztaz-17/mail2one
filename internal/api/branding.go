package api

import (
	"net/http"

	"mail2one/internal/core"
)

// handleBranding отдаёт название и иконку хаба.
func (s *Server) handleBranding(w http.ResponseWriter, r *http.Request) error {
	brand, err := s.core.Branding(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, brand)
	return nil
}

// handleSaveBranding сохраняет название и иконку.
func (s *Server) handleSaveBranding(w http.ResponseWriter, r *http.Request) error {
	var req core.Branding
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	brand, err := s.core.SaveBranding(r.Context(), req)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, brand)
	return nil
}
