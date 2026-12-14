package api

import (
	"net/http"

	"mail2one/internal/core"
)

// handleRules отдаёт все правила.
func (s *Server) handleRules(w http.ResponseWriter, r *http.Request) error {
	list, err := s.core.Rules(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": list})
	return nil
}

type ruleRequest struct {
	Name       string              `json:"name"`
	Enabled    bool                `json:"enabled"`
	AccountID  int64               `json:"account_id"`
	Stop       bool                `json:"stop"`
	Conditions core.RuleConditions `json:"conditions"`
	Actions    []core.RuleAction   `json:"actions"`
}

func (req ruleRequest) input() core.RuleInput {
	return core.RuleInput{
		Name: req.Name, Enabled: req.Enabled, AccountID: req.AccountID, Stop: req.Stop,
		Conditions: req.Conditions, Actions: req.Actions,
	}
}

// handleCreateRule создаёт правило.
func (s *Server) handleCreateRule(w http.ResponseWriter, r *http.Request) error {
	var req ruleRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	rule, err := s.core.CreateRule(r.Context(), req.input())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, rule)
	return nil
}

// handleUpdateRule перезаписывает правило.
func (s *Server) handleUpdateRule(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id правила")
	}
	var req ruleRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	rule, err := s.core.UpdateRule(r.Context(), id, req.input())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, rule)
	return nil
}

type ruleEnabledRequest struct {
	Enabled bool `json:"enabled"`
}

// handleRuleEnabled включает и выключает правило.
func (s *Server) handleRuleEnabled(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id правила")
	}
	var req ruleEnabledRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := s.core.SetRuleEnabled(r.Context(), id, req.Enabled); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleDeleteRule удаляет правило.
func (s *Server) handleDeleteRule(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id правила")
	}
	if err := s.core.DeleteRule(r.Context(), id); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handlePreviewRule показывает письма под правило.
func (s *Server) handlePreviewRule(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id правила")
	}
	preview, err := s.core.PreviewRule(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, preview)
	return nil
}

// handleApplyRule применяет правило.
func (s *Server) handleApplyRule(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id правила")
	}
	result, err := s.core.ApplyRule(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

type reorderRulesRequest struct {
	IDs []int64 `json:"ids"`
}

// handleReorderRules сохраняет новый порядок правил.
func (s *Server) handleReorderRules(w http.ResponseWriter, r *http.Request) error {
	var req reorderRulesRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := s.core.ReorderRules(r.Context(), req.IDs); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}
