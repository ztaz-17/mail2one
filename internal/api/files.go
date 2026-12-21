package api

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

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
	Name string `json:"name"`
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
	view, err := s.core.Files().RenameFile(r.Context(), id, req.Name)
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
	if err := s.core.Files().DeleteFile(r.Context(), id); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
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
