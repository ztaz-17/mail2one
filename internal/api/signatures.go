package api

import (
	"net/http"

	"mail2one/internal/core"
)

type signaturesPayload struct {
	Signatures []core.Signature `json:"signatures"`
}

// handleSignatures отдаёт подписи.
func (s *Server) handleSignatures(w http.ResponseWriter, r *http.Request) error {
	list, err := s.core.Signatures(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, signaturesPayload{Signatures: list})
	return nil
}

// handleSaveSignatures сохраняет список подписей.
func (s *Server) handleSaveSignatures(w http.ResponseWriter, r *http.Request) error {
	var req signaturesPayload
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	list, err := s.core.SaveSignatures(r.Context(), req.Signatures)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, signaturesPayload{Signatures: list})
	return nil
}
