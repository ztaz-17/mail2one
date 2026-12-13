package api

import (
	"net/http"

	"mail2one/internal/contracts"
	"mail2one/internal/core"
)

type accountServerRequest struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"`
	User     string `json:"user"`
	Secret   string `json:"secret"`
}

type accountRequest struct {
	Email string               `json:"email"`
	Name  string               `json:"name"`
	Color string               `json:"color"`
	IMAP  accountServerRequest `json:"imap"`
	SMTP  accountServerRequest `json:"smtp"`
}

// handleAddAccount проверяет соединение и подключает новый ящик.
func (s *Server) handleAddAccount(w http.ResponseWriter, r *http.Request) error {
	var req accountRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	account, err := s.core.AddAccount(r.Context(), core.AccountInput{
		Email: req.Email, Name: req.Name, Color: req.Color,
		IMAP: contracts.ServerConfig{
			Host: req.IMAP.Host, Port: req.IMAP.Port, Security: req.IMAP.Security,
			User: req.IMAP.User, Secret: req.IMAP.Secret,
		},
		SMTP: contracts.ServerConfig{
			Host: req.SMTP.Host, Port: req.SMTP.Port, Security: req.SMTP.Security,
			User: req.SMTP.User, Secret: req.SMTP.Secret,
		},
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, account)
	return nil
}

// handleDeleteAccount отключает ящик от хаба, почту на сервере не трогает.
func (s *Server) handleDeleteAccount(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id ящика")
	}
	if err := s.core.DeleteAccount(r.Context(), id); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

type accountUpdateRequest struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

// handleUpdateAccount меняет название и цвет ящика.
func (s *Server) handleUpdateAccount(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id ящика")
	}
	var req accountUpdateRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	account, err := s.core.UpdateAccount(r.Context(), id, req.Name, req.Color)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, account)
	return nil
}
