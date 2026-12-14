package api

import (
	"net/http"
	"strconv"

	"mail2one/internal/core"
)

// handleVirtualFolders отдаёт встроенные и сохранённые запросы.
func (s *Server) handleVirtualFolders(w http.ResponseWriter, r *http.Request) error {
	list, err := s.core.VirtualFolders(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"virtual": list})
	return nil
}

type virtualCreateRequest struct {
	Name      string  `json:"name"`
	Scope     string  `json:"scope"`
	Unread    bool    `json:"unread"`
	Flagged   bool    `json:"flagged"`
	HasAttach bool    `json:"has_attach"`
	LabelIDs  []int64 `json:"label_ids"`
	Text      string  `json:"text"`
	Role      string  `json:"role"`
	AccountID int64   `json:"account_id"`
	Snoozed   bool    `json:"snoozed"`
}

// handleCreateVirtualFolder сохраняет запрос.
func (s *Server) handleCreateVirtualFolder(w http.ResponseWriter, r *http.Request) error {
	var req virtualCreateRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	rules := core.VirtualRules{
		Scope: req.Scope, Unread: req.Unread, Flagged: req.Flagged,
		HasAttach: req.HasAttach, LabelIDs: req.LabelIDs, Text: req.Text, Role: req.Role, AccountID: req.AccountID, Snoozed: req.Snoozed,
	}
	view, err := s.core.CreateVirtualFolder(r.Context(), req.Name, rules)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, view)
	return nil
}

// handleDeleteVirtualFolder удаляет сохранённый запрос.
func (s *Server) handleDeleteVirtualFolder(w http.ResponseWriter, r *http.Request) error {
	if err := s.core.DeleteVirtualFolder(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleVirtualMessages отдаёт письма виртуальной папки.
func (s *Server) handleVirtualMessages(w http.ResponseWriter, r *http.Request) error {
	beforeID, _ := parseInt64(r.URL.Query().Get("before_id"))
	beforeDate, _ := parseInt64(r.URL.Query().Get("before_date"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.core.VirtualMessages(r.Context(), r.PathValue("id"), beforeDate, beforeID, limit)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": list})
	return nil
}

// handleUpdateVirtualFolder меняет сохранённый запрос.
func (s *Server) handleUpdateVirtualFolder(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	var req virtualCreateRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	rules := core.VirtualRules{
		Scope:     req.Scope,
		Unread:    req.Unread,
		Flagged:   req.Flagged,
		HasAttach: req.HasAttach,
		LabelIDs:  req.LabelIDs,
		Text:      req.Text,
		Role:      req.Role,
		Snoozed:   req.Snoozed,
	}
	item, err := s.core.UpdateVirtualFolder(r.Context(), id, req.Name, rules)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, item)
	return nil
}
