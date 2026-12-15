package api

import "net/http"

func (s *Server) handlePreferences(w http.ResponseWriter, r *http.Request) error {
	preferences, err := s.core.Preferences(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"preferences": preferences})
	return nil
}

func (s *Server) handleSavePreferences(w http.ResponseWriter, r *http.Request) error {
	var patch map[string]any
	if err := decodeJSON(r, &patch); err != nil {
		return err
	}
	preferences, err := s.core.SavePreferences(r.Context(), patch)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"preferences": preferences})
	return nil
}
