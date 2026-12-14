package api

import (
	"net/http"
)

type detectAccountRequest struct {
	Email string `json:"email"`
}

// handleDetectAccount подбирает серверы по домену адреса.
func (s *Server) handleDetectAccount(w http.ResponseWriter, r *http.Request) error {
	var req detectAccountRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	result, err := s.core.DetectAccount(r.Context(), req.Email)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}
