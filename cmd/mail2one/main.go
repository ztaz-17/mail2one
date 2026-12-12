// Command mail2one запускает ядро почтового хаба в одном из режимов.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"mail2one/internal/api"
	"mail2one/internal/platform/config"
	"mail2one/internal/platform/logging"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "mail2one:", err)
		os.Exit(1)
	}
}

func run() error {
	mode := flag.String("mode", "", "режим запуска: all, api, core, sync, worker")
	addr := flag.String("addr", "", "адрес HTTP, по умолчанию 127.0.0.1:8090")
	data := flag.String("data", "", "каталог с данными, по умолчанию ./data")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	// Флаги сильнее окружения.
	if *mode != "" {
		cfg.Mode = config.Mode(*mode)
	}
	if *addr != "" {
		cfg.Addr = *addr
	}
	if *data != "" {
		cfg.DataDir = *data
	}
	if err := cfg.Validate(); err != nil {
		return err
	}

	logger, err := logging.New(cfg.LogLevel, os.Stderr)
	if err != nil {
		return err
	}
	logger.Info("запуск mail2one", "mode", string(cfg.Mode), "data", cfg.DataDir)

	// Каталог данных создаём сразу: секреты, БД и бэкапы живут здесь.
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return fmt.Errorf("каталог данных: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.Mode.RunsHTTP() {
		return api.New(cfg, logger).Run(ctx)
	}

	logger.Info("фоновый режим в скелете без работы", "mode", string(cfg.Mode))
	<-ctx.Done()
	logger.Info("остановка по сигналу")
	return nil
}
