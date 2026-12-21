// Package config собирает настройки процесса из переменных окружения.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Mode режим запуска ядра.
type Mode string

const (
	ModeAll    Mode = "all"
	ModeAPI    Mode = "api"
	ModeCore   Mode = "core"
	ModeSync   Mode = "sync"
	ModeWorker Mode = "worker"
	ModeSetup  Mode = "setup"
	ModeWeb    Mode = "web"
)

const (
	defaultAddr          = "127.0.0.1:8090"
	defaultDataDir       = "./data"
	defaultMode          = ModeAll
	defaultLogLevel      = "info"
	defaultSync          = "5m"
	defaultBasePath      = "/mail2one"
	defaultWebStaticAddr = "127.0.0.1:5174"
	defaultWebDist       = "web/dist"
	defaultCoreURL       = "http://127.0.0.1:8092"
	defaultSyncAddr      = "127.0.0.1:8093"
	defaultFilesQuota    = int64(5 << 30)
	defaultFilesMaxFile  = int64(32 << 20)
)

// Config настройки одного процесса.
type Config struct {
	Addr      string
	DataDir   string
	Mode      Mode
	LogLevel  string
	SyncEvery time.Duration
	SetupFile string
	BasePath  string
	// Web-процесс: отдельный слушатель статики и адрес внутреннего API core.
	WebStaticAddr string
	WebDist       string
	CoreURL       string
	// Sync-процесс: адрес управления и адрес, куда core шлёт ему trigger.
	SyncAddr string
	SyncURL  string
	// PublicURL внешний адрес приложения (например, https://host/mail2one)
	// для OAuth redirect_uri; если пуст, core собирает его из заголовков web.
	PublicURL string
	// Файловый сервер (плагин «Облако»): общая квота и лимит одного файла.
	FilesQuota   int64
	FilesMaxFile int64
}

// Load читает окружение и подставляет значения по умолчанию.
func Load() (Config, error) {
	cfg := Config{
		Addr:          env("MAIL2ONE_ADDR", defaultAddr),
		DataDir:       env("MAIL2ONE_DATA", defaultDataDir),
		Mode:          Mode(env("MAIL2ONE_MODE", string(defaultMode))),
		LogLevel:      env("MAIL2ONE_LOG_LEVEL", defaultLogLevel),
		SetupFile:     env("MAIL2ONE_SETUP", ""),
		BasePath:      env("MAIL2ONE_BASE_PATH", defaultBasePath),
		WebStaticAddr: env("MAIL2ONE_WEB_STATIC_ADDR", defaultWebStaticAddr),
		WebDist:       env("MAIL2ONE_WEB_DIST", defaultWebDist),
		CoreURL:       env("MAIL2ONE_CORE_URL", defaultCoreURL),
		SyncAddr:      env("MAIL2ONE_SYNC_ADDR", defaultSyncAddr),
		SyncURL:       env("MAIL2ONE_SYNC_URL", ""),
		PublicURL:     strings.TrimRight(env("MAIL2ONE_PUBLIC_URL", ""), "/"),
		FilesQuota:    defaultFilesQuota,
		FilesMaxFile:  defaultFilesMaxFile,
	}
	every, err := time.ParseDuration(env("MAIL2ONE_SYNC_EVERY", defaultSync))
	if err != nil {
		return Config{}, fmt.Errorf("config: интервал синхронизации: %w", err)
	}
	cfg.SyncEvery = every
	if raw := strings.TrimSpace(os.Getenv("MAIL2ONE_FILES_QUOTA")); raw != "" {
		value, perr := strconv.ParseInt(raw, 10, 64)
		if perr != nil || value <= 0 {
			return Config{}, fmt.Errorf("config: MAIL2ONE_FILES_QUOTA должен быть положительным числом байт")
		}
		cfg.FilesQuota = value
	}
	if raw := strings.TrimSpace(os.Getenv("MAIL2ONE_FILES_MAX_FILE")); raw != "" {
		value, perr := strconv.ParseInt(raw, 10, 64)
		if perr != nil || value <= 0 {
			return Config{}, fmt.Errorf("config: MAIL2ONE_FILES_MAX_FILE должен быть положительным числом байт")
		}
		cfg.FilesMaxFile = value
	}
	return cfg, cfg.Validate()
}

// Validate проверяет режим и обязательные поля.
func (c Config) Validate() error {
	if !c.Mode.Valid() {
		return fmt.Errorf("config: неизвестный режим %q", c.Mode)
	}
	if strings.TrimSpace(c.Addr) == "" {
		return fmt.Errorf("config: пустой адрес HTTP")
	}
	if strings.TrimSpace(c.DataDir) == "" {
		return fmt.Errorf("config: пустой каталог данных")
	}
	if c.SyncEvery <= 0 {
		return fmt.Errorf("config: интервал синхронизации должен быть положительным")
	}
	if c.FilesQuota < 0 || c.FilesMaxFile < 0 {
		return fmt.Errorf("config: лимиты файлового сервера должны быть положительными")
	}
	if !strings.HasPrefix(c.BasePath, "/") || (c.BasePath != "/" && strings.HasSuffix(c.BasePath, "/")) {
		return fmt.Errorf("config: базовый путь должен начинаться с / и не заканчиваться им (кроме корня /)")
	}
	return nil
}

// BasePrefix возвращает префикс URL без завершающего слэша: для корня "/"
// это пустая строка, для "/mail2one" - "/mail2one". Нужен для ссылок вида
// "<prefix>/api/v1/...", чтобы в корневом режиме не получалось "//api".
func (c Config) BasePrefix() string {
	return strings.TrimRight(c.BasePath, "/")
}

// Valid сообщает, знает ли ядро такой режим.
func (m Mode) Valid() bool {
	switch m {
	case ModeAll, ModeAPI, ModeCore, ModeSync, ModeWorker, ModeSetup, ModeWeb:
		return true
	default:
		return false
	}
}

// RunsHTTP сообщает, поднимает ли режим HTTP-сервер.
func (m Mode) RunsHTTP() bool {
	return m == ModeAll || m == ModeAPI
}

// RunsSync сообщает, запускает ли режим фоновую синхронизацию и обслугу.
func (m Mode) RunsSync() bool {
	return m == ModeAll || m == ModeSync || m == ModeWorker
}

// DBPath путь к файлу базы.
func (c Config) DBPath() string {
	return filepath.Join(c.DataDir, "mail2one.db")
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}
