// Package logging создаёт логгер приложения на стандартном slog.
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
)

// New собирает текстовый логгер с уровнем из конфига.
// TODO: маскирование секретов в сообщениях появится вместе с первым ключом.
func New(level string, w io.Writer) (*slog.Logger, error) {
	l, err := parseLevel(level)
	if err != nil {
		return nil, err
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: l})), nil
}

func parseLevel(level string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("logging: неизвестный уровень %q", level)
	}
}
