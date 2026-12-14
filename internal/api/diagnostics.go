package api

import (
	"net/http"
)

// handleDiagnostics отдаёт сводку состояния ящиков.
func (s *Server) handleDiagnostics(w http.ResponseWriter, r *http.Request) error {
	view, err := s.core.Diagnostics(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

// handleCheckAccount проверяет IMAP и SMTP одного ящика.
func (s *Server) handleCheckAccount(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id ящика")
	}
	result, err := s.core.CheckAccount(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}
