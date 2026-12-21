package api

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"mail2one/internal/core"
	"mail2one/internal/files"
)

// requireFiles проверяет, что плагин «Облако» включён.
func (s *Server) requireFiles(r *http.Request) error {
	enabled, err := s.core.PluginEnabled(r.Context(), files.PluginID)
	if err != nil {
		return err
	}
	if !enabled {
		return errFilesDisabled
	}
	return nil
}

var errFilesDisabled = errors.New("files: плагин выключен")

func parseInt64Default(raw string, def int64) (int64, error) {
	if strings.TrimSpace(raw) == "" {
		return def, nil
	}
	return parseInt64(raw)
}

func (s *Server) handlePlugins(w http.ResponseWriter, r *http.Request) error {
	list, err := s.core.Plugins(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugins": list})
	return nil
}

type pluginToggleRequest struct {
	Enabled bool `json:"enabled"`
}

func (s *Server) handlePluginToggle(w http.ResponseWriter, r *http.Request) error {
	var req pluginToggleRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := s.core.SetPluginEnabled(r.Context(), r.PathValue("id"), req.Enabled); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) handleFilesList(w http.ResponseWriter, r *http.Request) error {
	if err := s.requireFiles(r); err != nil {
		return err
	}
	folderID, err := parseInt64Default(r.URL.Query().Get("folder_id"), 0)
	if err != nil {
		return badRequest("неверный id папки")
	}
	result, err := s.core.Files().List(r.Context(), folderID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

type folderRequest struct {
	Name     string `json:"name"`
	ParentID int64  `json:"parent_id"`
}

func (s *Server) handleFileFolderCreate(w http.ResponseWriter, r *http.Request) error {
	if err := s.requireFiles(r); err != nil {
		return err
	}
	var req folderRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	folder, err := s.core.Files().CreateFolder(r.Context(), req.ParentID, req.Name)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, folder)
	return nil
}

type renameRequest struct {
	Name          string `json:"name"`
	RetentionDays *int   `json:"retention_days,omitempty"`
}

func (s *Server) handleFileFolderRename(w http.ResponseWriter, r *http.Request) error {
	if err := s.requireFiles(r); err != nil {
		return err
	}
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id папки")
	}
	var req renameRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	folder, err := s.core.Files().RenameFolder(r.Context(), id, req.Name)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, folder)
	return nil
}

func (s *Server) handleFileFolderDelete(w http.ResponseWriter, r *http.Request) error {
	if err := s.requireFiles(r); err != nil {
		return err
	}
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id папки")
	}
	if err := s.core.Files().DeleteFolder(r.Context(), id); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request) error {
	if err := s.requireFiles(r); err != nil {
		return err
	}
	limits := s.core.Files().Limits()
	// Запас на multipart-заголовки и границы; сам файл ограничивает сервис.
	r.Body = http.MaxBytesReader(w, r.Body, limits.MaxFile+(1<<20))
	// Читаем multipart потоком, а не через ParseMultipartForm: иначе Go
	// складывает файл в TMPDIR (второй гигабайт на диске), а при обрыве
	// соединения или вкладки временный multipart-* остаётся мусором.
	reader, err := r.MultipartReader()
	if err != nil {
		return badRequest("не удалось разобрать загрузку")
	}
	folderID := int64(0)
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			return badRequest("не выбран файл")
		}
		if err != nil {
			if uploadTooLarge(err) {
				return files.ErrTooLarge
			}
			return badRequest("не удалось разобрать загрузку")
		}
		switch part.FormName() {
		case "folder_id":
			raw, rerr := io.ReadAll(io.LimitReader(part, 64))
			_ = part.Close()
			if rerr != nil {
				if uploadTooLarge(rerr) {
					return files.ErrTooLarge
				}
				return badRequest("не удалось разобрать загрузку")
			}
			id, perr := parseInt64Default(strings.TrimSpace(string(raw)), 0)
			if perr != nil {
				return badRequest("неверный id папки")
			}
			folderID = id
		case "file":
			view, uerr := s.core.Files().Upload(r.Context(), folderID, part.FileName(), part.Header.Get("Content-Type"), part)
			_ = part.Close()
			if uerr != nil {
				if uploadTooLarge(uerr) {
					return files.ErrTooLarge
				}
				return uerr
			}
			writeJSON(w, http.StatusCreated, view)
			return nil
		default:
			_ = part.Close()
		}
	}
}

func uploadTooLarge(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "too large")
}

func (s *Server) handleFileRename(w http.ResponseWriter, r *http.Request) error {
	if err := s.requireFiles(r); err != nil {
		return err
	}
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id файла")
	}
	var req renameRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	view, err := s.core.Files().UpdateFile(r.Context(), id, req.Name, req.RetentionDays)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

func (s *Server) handleFileDelete(w http.ResponseWriter, r *http.Request) error {
	if err := s.requireFiles(r); err != nil {
		return err
	}
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id файла")
	}
	trashed, err := s.core.Files().DeleteFileOrTrash(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "trashed": trashed})
	return nil
}

// handleFileRestore возвращает файл из корзины облака.
func (s *Server) handleFileRestore(w http.ResponseWriter, r *http.Request) error {
	if err := s.requireFiles(r); err != nil {
		return err
	}
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id файла")
	}
	view, err := s.core.Files().RestoreFile(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

// handleFilesTrash отдаёт корзину облака и срок карантина.
func (s *Server) handleFilesTrash(w http.ResponseWriter, r *http.Request) error {
	if err := s.requireFiles(r); err != nil {
		return err
	}
	filesList, err := s.core.Files().ListTrash(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"files": filesList, "quarantine_days": files.TrashQuarantineDays,
	})
	return nil
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) error {
	if err := s.requireFiles(r); err != nil {
		return err
	}
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id файла")
	}
	view, file, err := s.core.Files().Open(r.Context(), id)
	if err != nil {
		return err
	}
	defer file.Close()
	contentType := view.MIME
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": view.Name})
	if disposition == "" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.FormatInt(view.Size, 10))
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, file)
	return nil
}

// handleFileAttachmentUpload принимает файл, который не влез в письмо:
// кладёт его в папку вложений и сразу создаёт публичную ссылку.
func (s *Server) handleFileAttachmentUpload(w http.ResponseWriter, r *http.Request) error {
	if err := s.requireFiles(r); err != nil {
		return err
	}
	limits := s.core.Files().Limits()
	r.Body = http.MaxBytesReader(w, r.Body, limits.MaxFile+(1<<20))
	reader, err := r.MultipartReader()
	if err != nil {
		return badRequest("не удалось разобрать загрузку")
	}
	locale := r.URL.Query().Get("locale")
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			return badRequest("не выбран файл")
		}
		if err != nil {
			if uploadTooLarge(err) {
				return files.ErrTooLarge
			}
			return badRequest("не удалось разобрать загрузку")
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}
		folder, ferr := s.core.EnsureAttachmentsFolder(r.Context(), locale)
		if ferr != nil {
			_ = part.Close()
			return ferr
		}
		name, nerr := s.core.Files().UniqueName(r.Context(), folder.ID, part.FileName())
		if nerr != nil {
			_ = part.Close()
			return nerr
		}
		view, uerr := s.core.Files().UploadAttachment(r.Context(), folder.ID, name, part.Header.Get("Content-Type"), part)
		_ = part.Close()
		if uerr != nil {
			if uploadTooLarge(uerr) {
				return files.ErrTooLarge
			}
			return uerr
		}
		link, lerr := s.core.CreateFileLink(r.Context(), view.ID, s.publicBaseURL(r))
		if lerr != nil {
			_ = s.core.Files().DeleteFile(r.Context(), view.ID)
			return lerr
		}
		writeJSON(w, http.StatusCreated, map[string]any{"file": view, "link": link})
		return nil
	}
}

// handleFileCreateLink выдаёт публичную ссылку на уже лежащий в облаке файл.
func (s *Server) handleFileCreateLink(w http.ResponseWriter, r *http.Request) error {
	if err := s.requireFiles(r); err != nil {
		return err
	}
	id, err := parseInt64(r.PathValue("id"))
	if err != nil {
		return badRequest("неверный id файла")
	}
	link, err := s.core.CreateFileLink(r.Context(), id, s.publicBaseURL(r))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, link)
	return nil
}

type filesSettingsResponse struct {
	RetentionDays      int   `json:"retention_days"`
	MaxAttachmentBytes int64 `json:"max_attachment_bytes"`
}

func (s *Server) handleFilesSettings(w http.ResponseWriter, r *http.Request) error {
	days, err := s.core.FilesRetentionDays(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, filesSettingsResponse{RetentionDays: days, MaxAttachmentBytes: core.MaxAttachmentBytes})
	return nil
}

func (s *Server) handleSaveFilesSettings(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		RetentionDays int `json:"retention_days"`
	}
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	moved, purged, err := s.core.SetFilesRetentionDays(r.Context(), req.RetentionDays)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"retention_days": req.RetentionDays, "removed": moved, "purged": purged,
		"quarantine_days": files.TrashQuarantineDays, "max_attachment_bytes": core.MaxAttachmentBytes,
	})
	return nil
}

// handlePublicFileDownload отдаёт файл по ссылке из письма без входа.
func (s *Server) handlePublicFileDownload(w http.ResponseWriter, r *http.Request) error {
	view, file, err := s.core.PublicFile(r.Context(), r.PathValue("token"))
	if err != nil {
		if errors.Is(err, core.ErrNotFound) {
			writeError(w, http.StatusNotFound, "files.link_not_found", "ссылка не найдена или истекла")
			return nil
		}
		return err
	}
	defer file.Close()
	name := view.Name
	if strings.TrimSpace(name) == "" {
		name = "file"
	}
	mimeType := view.MIME
	if strings.TrimSpace(mimeType) == "" {
		mimeType = "application/octet-stream"
	}
	w.Header().Set("Cache-Control", "no-store, private")
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Length", strconv.FormatInt(view.Size, 10))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.WriteHeader(http.StatusOK)
	_, err = io.Copy(w, file)
	return err
}

func parseCloudAttachmentRefs(raw string) ([]core.CloudAttachmentRef, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var refs []core.CloudAttachmentRef
	if err := json.Unmarshal([]byte(raw), &refs); err != nil {
		return nil, badRequest("не разобрал облачные вложения")
	}
	return refs, nil
}
