// Package config собирает настройки процесса из переменных окружения.
package config

import (
	"fmt"
	"os"
	"path/filepath"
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
)

const (
	defaultAddr     = "127.0.0.1:8090"
	defaultDataDir  = "./data"
	defaultMode     = ModeAll
	defaultLogLevel = "info"
	defaultSync     = "5m"
	defaultKeep     = "7"
	defaultBasePath = "/mail2one"
)

// Config настройки одного процесса.
type Config struct {
	Addr       string
	DataDir    string
	Mode       Mode
	LogLevel   string
	SyncEvery  time.Duration
	BackupDir  string
	BackupKeep int
	SetupFile  string
	BasePath   string
}

// Load читает окружение и подставляет значения по умолчанию.
func Load() (Config, error) {
	cfg := Config{
		Addr:      env("MAIL2ONE_ADDR", defaultAddr),
		DataDir:   env("MAIL2ONE_DATA", defaultDataDir),
		Mode:      Mode(env("MAIL2ONE_MODE", string(defaultMode))),
		LogLevel:  env("MAIL2ONE_LOG_LEVEL", defaultLogLevel),
		BackupDir: env("MAIL2ONE_BACKUP_DIR", ""),
		SetupFile: env("MAIL2ONE_SETUP", ""),
		BasePath:  env("MAIL2ONE_BASE_PATH", defaultBasePath),
	}
	every, err := time.ParseDuration(env("MAIL2ONE_SYNC_EVERY", defaultSync))
	if err != nil {
		return Config{}, fmt.Errorf("config: интервал синхронизации: %w", err)
	}
	cfg.SyncEvery = every
	keep := env("MAIL2ONE_BACKUP_KEEP", defaultKeep)
	if _, err := fmt.Sscanf(keep, "%d", &cfg.BackupKeep); err != nil || cfg.BackupKeep < 1 {
		return Config{}, fmt.Errorf("config: сколько копий бэкапа хранить, ожидалось число, получено %q", keep)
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
	if !strings.HasPrefix(c.BasePath, "/") || strings.HasSuffix(c.BasePath, "/") {
		return fmt.Errorf("config: базовый путь должен начинаться с / и не заканчиваться им")
	}
	return nil
}

// Valid сообщает, знает ли ядро такой режим.
func (m Mode) Valid() bool {
	switch m {
	case ModeAll, ModeAPI, ModeCore, ModeSync, ModeWorker, ModeSetup:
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

// BackupDirOr возвращает каталог бэкапов: настройку или каталог рядом с данными.
func (c Config) BackupDirOr() string {
	if c.BackupDir != "" {
		return c.BackupDir
	}
	return filepath.Join(c.DataDir, "backup")
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}
