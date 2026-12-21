package api

import (
	"encoding/csv"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"mail2one/internal/core"
)

// handleAccounts отдаёт список ящиков.
func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) error {
	accounts, err := s.core.Accounts(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": accounts})
	return nil
}

// handleFolders отдаёт папки всех ящиков.
func (s *Server) handleFolders(w http.ResponseWriter, r *http.Request) error {
	folders, err := s.core.Folders(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": folders})
	return nil
}

// handleMessages отдаёт страницу писем папки.
func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) error {
	folderID, err := parseInt64(r.URL.Query().Get("folder_id"))
	if err != nil {
		return badRequest("неверный folder_id")
	}
	beforeID, _ := parseInt64(r.URL.Query().Get("before_id"))
	beforeDate, _ := parseInt64(r.URL.Query().Get("before_date"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.core.Messages(r.Context(), folderID, beforeDate, beforeID, limit)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": list})
	return nil
}

// handleMessage отдаёт письмо целиком.
func (s *Server) handleMessage(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id письма")
	}
	var msg core.MessageFull
	query := r.URL.Query()
	allowImages := query.Get("images") == "1"
	virtualID := query.Get("virtual")
	msg, err = s.core.MessageInContext(r.Context(), id, allowImages, virtualID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, msg)
	return nil
}

// handleAttachment отдаёт вложение письма.
func (s *Server) handleAttachment(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id письма")
	}
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		return badRequest("неверный номер вложения")
	}
	att, err := s.core.Attachment(r.Context(), id, index)
	if err != nil {
		return err
	}
	name := att.Filename
	if name == "" {
		name = "attachment"
	}
	ctype := att.ContentType
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=600")
	w.Header().Set("Content-Length", strconv.FormatInt(att.Size, 10))
	_, _ = w.Write(att.Data)
	return nil
}

// handleCID отдаёт встроенную картинку письма.
func (s *Server) handleCID(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id письма")
	}
	cid, err := url.PathUnescape(r.PathValue("cid"))
	if err != nil {
		return badRequest("неверный Content-ID")
	}
	att, err := s.core.CIDAttachment(r.Context(), id, cid)
	if err != nil {
		return err
	}
	ctype := att.ContentType
	if !strings.HasPrefix(ctype, "image/") {
		ctype = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Length", strconv.FormatInt(att.Size, 10))
	_, _ = w.Write(att.Data)
	return nil
}

// handleSync запускает синхронизацию в фоне.
func (s *Server) handleSync(w http.ResponseWriter, _ *http.Request) error {
	s.core.TriggerSync()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
	return nil
}

// handleSyncStatus отдаёт состояние синхронизации.
func (s *Server) handleSyncStatus(w http.ResponseWriter, _ *http.Request) error {
	writeJSON(w, http.StatusOK, s.core.SyncStatus())
	return nil
}

// handleJournal отдаёт журнал событий.
func (s *Server) handleJournal(w http.ResponseWriter, r *http.Request) error {
	kind := r.URL.Query().Get("kind")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.core.Journal(r.Context(), kind, limit)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": list})
	return nil
}

func parseInt64(s string) (int64, error) {
	if s == "" {
		return 0, fmt.Errorf("пусто")
	}
	return strconv.ParseInt(s, 10, 64)
}

type snoozeRequest struct {
	Until int64 `json:"until"`
}

// handleSnoozeMessage откладывает письмо до указанного времени.
func (s *Server) handleSnoozeMessage(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id письма")
	}
	var req snoozeRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := s.core.SnoozeMessage(r.Context(), id, time.Unix(req.Until, 0)); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleUnsnoozeMessage возвращает письмо из отложенных.
func (s *Server) handleUnsnoozeMessage(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id письма")
	}
	if err := s.core.UnsnoozeMessage(r.Context(), id); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleMessageRaw отдаёт исходное письмо в формате .eml.
func (s *Server) handleMessageRaw(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id письма")
	}
	raw, err := s.core.MessageRaw(r.Context(), id)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "message/rfc822")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fmt.Sprintf("message-%d.eml", id)}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(raw)
	return nil
}

// handleMessageAttachmentsZip отдаёт все вложения письма одним архивом.
func (s *Server) handleMessageAttachmentsZip(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id письма")
	}
	data, err := s.core.MessageAttachmentsZip(r.Context(), id)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fmt.Sprintf("attachments-%d.zip", id)}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(data)
	return nil
}

// handleClearJournal очищает журнал событий.
func (s *Server) handleClearJournal(w http.ResponseWriter, r *http.Request) error {
	removed, err := s.core.ClearJournal(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
	return nil
}

// handleJournalExport выгружает журнал в CSV с учётом фильтра по типу.
func (s *Server) handleJournalExport(w http.ResponseWriter, r *http.Request) error {
	kind := r.URL.Query().Get("kind")
	list, err := s.core.Journal(r.Context(), kind, 5000)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "journal.csv"}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	writer := csv.NewWriter(w)
	_ = writer.Write([]string{"id", "at", "kind", "account_id", "message", "detail"})
	for _, entry := range list {
		_ = writer.Write([]string{
			strconv.FormatInt(entry.ID, 10),
			entry.At.Format(time.RFC3339),
			csvSafe(entry.Kind),
			strconv.FormatInt(entry.AccountID, 10),
			csvSafe(entry.Message),
			csvSafe(entry.Detail),
		})
	}
	writer.Flush()
	return nil
}

// csvSafe защищает от формул в табличных редакторах.
func csvSafe(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	}
	return value
}
