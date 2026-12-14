package api

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"

	"mail2one/internal/themes"
)

// handleThemes отдаёт список тем и активную тему. Доступен без входа, чтобы
// экран входа тоже получил оформление.
func (s *Server) handleThemes(w http.ResponseWriter, r *http.Request) error {
	if s.themes == nil {
		return errors.New("темы не инициализированы")
	}
	list, active, options, err := s.themes.List()
	if err != nil {
		return err
	}
	manifest, _, err := s.themes.Active()
	if err != nil {
		return err
	}
	templates, err := s.themes.ActiveTemplates(active)
	if err != nil {
		s.logger.Warn("темы: шаблоны", "error", err)
		templates = map[string]string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"themes":    list,
		"active":    active,
		"options":   options,
		"manifest":  manifest.Manifest,
		"css_url":   manifest.CSSURL,
		"templates": templates,
	})
	return nil
}

var themeMIME = map[string]string{
	".css":   "text/css; charset=utf-8",
	".woff2": "font/woff2",
	".woff":  "font/woff",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".webp":  "image/webp",
	".gif":   "image/gif",
	".svg":   "image/svg+xml",
}

// handleThemeFile отдаёт css, шрифты и картинки темы.
func (s *Server) handleThemeFile(w http.ResponseWriter, r *http.Request) error {
	if s.themes == nil {
		return errors.New("темы не инициализированы")
	}
	id := r.PathValue("id")
	rel := r.PathValue("path")
	ext := strings.ToLower(path.Ext(rel))
	contentType, ok := themeMIME[ext]
	if !ok {
		return badRequest("такой файл темы отдавать нельзя")
	}
	full, err := s.themes.File(id, rel)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=300")
	http.ServeFile(w, r, full)
	return nil
}

// handleInstallTheme ставит ZIP-пакет темы.
func (s *Server) handleInstallTheme(w http.ResponseWriter, r *http.Request) error {
	if s.themes == nil {
		return errors.New("темы не инициализированы")
	}
	r.Body = http.MaxBytesReader(w, r.Body, themes.MaxArchiveSize+1024*1024)
	if err := r.ParseMultipartForm(themes.MaxArchiveSize + 1024*1024); err != nil {
		return badRequest("не удалось прочитать архив")
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		return badRequest("нужен файл темы")
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return badRequest("не удалось прочитать архив")
	}
	manifest, err := s.themes.InstallZIP(data)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, manifest)
	return nil
}

type themeActiveRequest struct {
	ID string `json:"id"`
}

// handleActivateTheme включает тему.
func (s *Server) handleActivateTheme(w http.ResponseWriter, r *http.Request) error {
	if s.themes == nil {
		return errors.New("темы не инициализированы")
	}
	var req themeActiveRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := s.themes.SetActive(req.ID); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

type themeOptionsRequest struct {
	ID      string         `json:"id"`
	Options map[string]any `json:"options"`
}

// handleThemeOptions сохраняет настройки темы.
func (s *Server) handleThemeOptions(w http.ResponseWriter, r *http.Request) error {
	if s.themes == nil {
		return errors.New("темы не инициализированы")
	}
	var req themeOptionsRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := s.themes.SetOptions(req.ID, req.Options); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleDeleteTheme удаляет установленную тему.
func (s *Server) handleDeleteTheme(w http.ResponseWriter, r *http.Request) error {
	if s.themes == nil {
		return errors.New("темы не инициализированы")
	}
	if err := s.themes.Delete(r.PathValue("id")); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// handleDownloadTheme отдаёт ZIP с темой.
func (s *Server) handleDownloadTheme(w http.ResponseWriter, r *http.Request) error {
	if s.themes == nil {
		return errors.New("темы не инициализированы")
	}
	id := r.PathValue("id")
	data, err := s.themes.ZIP(id)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": id + ".zip"}))
	_, _ = w.Write(data)
	return nil
}
