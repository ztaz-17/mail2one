package api

import (
	"errors"
	"io"
	"net/http"

	"mail2one/internal/core"
)

const maxSendBody = 64 << 20

// handleSend принимает письмо с вложениями и отправляет его.
func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxSendBody)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		return badRequest("не разобрал форму: " + err.Error())
	}
	accountID, err := parseInt64(r.FormValue("account_id"))
	if err != nil {
		return badRequest("неверный account_id")
	}
	in := core.SendInput{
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
				return errors.New("api: открытие вложения: " + err.Error())
			}
			data, readErr := io.ReadAll(io.LimitReader(file, core.MaxAttachmentBytes+1))
			_ = file.Close()
			if readErr != nil {
				return errors.New("api: чтение вложения: " + readErr.Error())
			}
			if len(data) > core.MaxAttachmentBytes {
				return badRequest("вложение больше допустимого размера")
			}
			in.Attachments = append(in.Attachments, core.SendAttachment{
				Filename:    fh.Filename,
				ContentType: fh.Header.Get("Content-Type"),
				Data:        data,
			})
		}
	}
	if err := s.core.Send(r.Context(), in); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleSettings отдаёт настройки хаба.
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) error {
	view, err := s.core.Settings(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}
