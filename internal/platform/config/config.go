// Package config собирает настройки процесса из переменных окружения.
package config

import (
	"fmt"
	"os"
	"strings"
)

// Mode режим запуска ядра.
type Mode string

const (
	ModeAll    Mode = "all"
	ModeAPI    Mode = "api"
	ModeCore   Mode = "core"
	ModeSync   Mode = "sync"
	ModeWorker Mode = "worker"
)

const (
	defaultAddr     = "127.0.0.1:8090"
	defaultDataDir  = "./data"
	defaultMode     = ModeAll
	defaultLogLevel = "info"
)

// Config настройки одного процесса.
type Config struct {
	Addr     string
	DataDir  string
	Mode     Mode
	LogLevel string
}

// Load читает окружение и подставляет значения по умолчанию.
func Load() (Config, error) {
	cfg := Config{
		Addr:     env("MAIL2ONE_ADDR", defaultAddr),
		DataDir:  env("MAIL2ONE_DATA", defaultDataDir),
		Mode:     Mode(env("MAIL2ONE_MODE", string(defaultMode))),
		LogLevel: env("MAIL2ONE_LOG_LEVEL", defaultLogLevel),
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
	return nil
}

// Valid сообщает, знает ли ядро такой режим.
func (m Mode) Valid() bool {
	switch m {
	case ModeAll, ModeAPI, ModeCore, ModeSync, ModeWorker:
		return true
	default:
		return false
	}
}

// RunsHTTP сообщает, поднимает ли режим HTTP-сервер.
func (m Mode) RunsHTTP() bool {
	return m == ModeAll || m == ModeAPI
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}
