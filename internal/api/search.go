package api

import (
	"net/http"
	"strconv"
)

// handleSearch ищет письма по локальной копии.
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) error {
	query := r.URL.Query().Get("q")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.core.Search(r.Context(), query, limit)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": list})
	return nil
}
