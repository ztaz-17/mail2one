package api

import (
	"net/http"
)

// handleThread отдаёт полное дерево переписки письма по References/In-Reply-To
// среди всех папок ящика.
func (s *Server) handleThread(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id письма")
	}
	nodes, err := s.core.Thread(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
	return nil
}
