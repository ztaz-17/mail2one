package api

import (
	"net/http"

	"mail2one/internal/core"
)

// handleReplyReminder отдаёт настройки напоминания о неответе.
func (s *Server) handleReplyReminder(w http.ResponseWriter, r *http.Request) error {
	cfg, err := s.core.ReplyReminder(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, cfg)
	return nil
}

// handleSaveReplyReminder сохраняет настройки напоминания.
func (s *Server) handleSaveReplyReminder(w http.ResponseWriter, r *http.Request) error {
	var req core.ReplyReminderConfig
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	cfg, err := s.core.SaveReplyReminder(r.Context(), req)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, cfg)
	return nil
}

// handleReminders отдаёт письма без ответа.
func (s *Server) handleReminders(w http.ResponseWriter, r *http.Request) error {
	list, err := s.core.Reminders(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"reminders": list})
	return nil
}

// handleDismissReminder отмечает напоминание показанным.
func (s *Server) handleDismissReminder(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id напоминания")
	}
	if err := s.core.DismissReminder(r.Context(), id); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}
