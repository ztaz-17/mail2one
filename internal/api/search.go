package api

import (
	"net/http"
	"strconv"

	"mail2one/internal/core"
)

// handleSearch ищет письма по локальной копии.
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) error {
	query := r.URL.Query().Get("q")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	folderID, _ := strconv.ParseInt(r.URL.Query().Get("folder_id"), 10, 64)
	labelID, _ := strconv.ParseInt(r.URL.Query().Get("label_id"), 10, 64)
	virtualID := r.URL.Query().Get("virtual_id")
	list, err := s.core.SearchScoped(r.Context(), query, core.SearchScope{
		FolderID:  folderID,
		LabelID:   labelID,
		VirtualID: virtualID,
	}, limit)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": list})
	return nil
}
