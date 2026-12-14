package api

import (
	"net/http"

	"mail2one/internal/core"
)

type unsubscribeRequest struct {
	URL string `json:"url"`
}

// handleUnsubscribeOneClick отправляет отписку в один клик по ссылке письма.
func (s *Server) handleUnsubscribeOneClick(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id письма")
	}
	var req unsubscribeRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := s.core.UnsubscribeOneClick(r.Context(), id, req.URL); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

var _ = core.ErrUnsubscribeInvalid
