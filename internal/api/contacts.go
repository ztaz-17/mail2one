package api

import (
	"net/http"
	"strconv"
)

// handleContacts отдаёт подсказки адресов из истории писем.
func (s *Server) handleContacts(w http.ResponseWriter, r *http.Request) error {
	query := r.URL.Query().Get("q")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.core.Contacts(r.Context(), query, limit)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"contacts": list})
	return nil
}
