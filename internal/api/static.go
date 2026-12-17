package api

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// CSP статики и API совпадает с web/scripts/serve.mjs: скрипты только свои.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

var staticMIME = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".gif":   "image/gif",
	".webp":  "image/webp",
	".ico":   "image/x-icon",
	".woff2": "font/woff2",
	".txt":   "text/plain; charset=utf-8",
}

// NewStaticHandler отдаёт собранный фронтенд из distDir под basePath.
// Web-процесс сам обслуживает статику, отдельный Node-сервер не нужен.
func NewStaticHandler(basePath, distDir string) http.Handler {
	dist, err := filepath.Abs(distDir)
	if err != nil {
		dist = distDir
	}
	base := strings.TrimSuffix(basePath, "/")
	indexPath := filepath.Join(dist, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("X-Frame-Options", "DENY")
		header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		header.Set("Content-Security-Policy", contentSecurityPolicy)
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rawPath := r.URL.Path
		if rawPath != base && !strings.HasPrefix(rawPath, base+"/") {
			http.NotFound(w, r)
			return
		}
		rel := strings.TrimPrefix(rawPath, base)
		if rel == "" || rel == "/" {
			rel = "/index.html"
		}
		clean := path.Clean("/" + rel)
		filePath := filepath.Join(dist, filepath.FromSlash(clean))
		if !strings.HasPrefix(filePath, dist+string(filepath.Separator)) && filePath != indexPath {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		info, statErr := os.Stat(filePath)
		if statErr != nil || info.IsDir() {
			// Маршруты React без расширения отдают index.html.
			if path.Ext(clean) == "" {
				data, readErr := os.ReadFile(indexPath)
				if readErr != nil {
					http.Error(w, "index.html not found", http.StatusInternalServerError)
					return
				}
				header.Set("Content-Type", "text/html; charset=utf-8")
				header.Set("Cache-Control", "no-cache")
				_, _ = w.Write(data)
				return
			}
			http.NotFound(w, r)
			return
		}
		data, readErr := os.ReadFile(filePath)
		if readErr != nil {
			http.Error(w, "read error", http.StatusInternalServerError)
			return
		}
		ext := strings.ToLower(path.Ext(filePath))
		header.Set("Content-Type", staticMIME[ext])
		if strings.HasPrefix(clean, "/assets/") {
			header.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			header.Set("Cache-Control", "no-cache")
		}
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(data)
	})
}
