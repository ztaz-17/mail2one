package api

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"mail2one/internal/core"
)

// handleSaveDraft сохраняет черновик в папку черновиков и локально.
func (s *Server) handleSaveDraft(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxSendBody)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		return badRequest("не разобрал форму: " + err.Error())
	}
	accountID, err := parseInt64(r.FormValue("account_id"))
	if err != nil {
		return badRequest("неверный account_id")
	}
	in := core.DraftInput{
		DraftID:    r.FormValue("draft_id"),
		AccountID:  accountID,
		FromName:   r.FormValue("from_name"),
		FromAddr:   r.FormValue("from_addr"),
		To:         r.FormValue("to"),
		Cc:         r.FormValue("cc"),
		Bcc:        r.FormValue("bcc"),
		Subject:    r.FormValue("subject"),
		Text:       r.FormValue("text"),
		HTML:       r.FormValue("html"),
		PublicBase: s.publicBaseURL(r),
		Locale:     r.FormValue("locale"),
	}
	cloudRefs, err := parseCloudAttachmentRefs(r.FormValue("cloud_attachments"))
	if err != nil {
		return err
	}
	in.CloudAttachments = cloudRefs
	if files := r.MultipartForm.File["files"]; len(files) > 0 {
		for _, fh := range files {
			file, err := fh.Open()
			if err != nil {
				continue
			}
			data, readErr := io.ReadAll(io.LimitReader(file, core.MaxAttachmentBytes+1))
			_ = file.Close()
			if readErr != nil || len(data) > core.MaxAttachmentBytes {
				return badRequest("вложение больше допустимого размера")
			}
			in.Attachments = append(in.Attachments, core.SendAttachment{
				Filename: fh.Filename, ContentType: fh.Header.Get("Content-Type"), Data: data,
			})
		}
	}
	view, err := s.core.SaveDraft(r.Context(), in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, view)
	return nil
}

// handleDraftAttachment отдаёт вложение черновика для возврата в композер.
func (s *Server) handleDraftAttachment(w http.ResponseWriter, r *http.Request) error {
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		return badRequest("неверный номер вложения")
	}
	att, err := s.core.DraftAttachment(r.Context(), r.PathValue("id"), index)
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
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(att.Size, 10))
	_, _ = w.Write(att.Data)
	return nil
}

// handleMessageAsDraft открывает письмо из «Черновиков» в редакторе, даже
// если оно попало туда переносом из другой папки и записи drafts ещё нет.
func (s *Server) handleMessageAsDraft(w http.ResponseWriter, r *http.Request) error {
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id письма")
	}
	content, err := s.core.EditMessageAsDraft(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, content)
	return nil
}

// handleDraftContent отдаёт черновик с текстом.
func (s *Server) handleDraftContent(w http.ResponseWriter, r *http.Request) error {
	content, err := s.core.GetDraftContent(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, content)
	return nil
}

// handleDrafts отдаёт локальные черновики.
func (s *Server) handleDrafts(w http.ResponseWriter, r *http.Request) error {
	list, err := s.core.ListDrafts(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"drafts": list})
	return nil
}

type draftSendRequest struct {
	ScheduledAt int64 `json:"scheduled_at"`
}

// handleSendDraft ставит черновик в очередь или отправляет сразу.
func (s *Server) handleSendDraft(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	var req draftSendRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	at := time.Now()
	if req.ScheduledAt > 0 {
		at = time.Unix(req.ScheduledAt, 0)
	}
	view, err := s.core.ScheduleDraft(r.Context(), id, at)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

// handleCancelDraft снимает черновик с отправки.
func (s *Server) handleCancelDraft(w http.ResponseWriter, r *http.Request) error {
	if err := s.core.CancelDraftSend(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleDeleteDraft удаляет черновик и его серверную копию.
func (s *Server) handleDeleteDraft(w http.ResponseWriter, r *http.Request) error {
	if err := s.core.DeleteDraft(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

var _ = errors.Is
