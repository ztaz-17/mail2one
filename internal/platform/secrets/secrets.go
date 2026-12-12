// Package secrets хранит пароли и токены за абстракцией Store.
//
// Основной бэкенд в планах - github.com/zalando/go-keyring:
// Windows Credential Manager, macOS Keychain, Linux Secret Service.
// TODO: подключить go-keyring, когда появится первая внешняя зависимость.
// Файловый фолбэк нужен для headless-сервера, где нет D-Bus и keyring.
package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrNotFound секрет с таким ключом не найден.
var ErrNotFound = errors.New("secrets: секрет не найден")

// Store доступ к секретам по имени.
type Store interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string) error
	Delete(ctx context.Context, key string) error
}

// FileStore фолбэк: каталог 0700, по файлу 0600 на секрет.
type FileStore struct {
	dir string
}

// NewFileStore создаёт каталог секретов с правами 0700.
func NewFileStore(dir string) (*FileStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("secrets: каталог: %w", err)
	}
	return &FileStore{dir: dir}, nil
}

// Get читает секрет. ErrNotFound значит, что ключ не заведён.
func (s *FileStore) Get(ctx context.Context, key string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	p, err := s.path(key)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("secrets: чтение: %w", err)
	}
	return string(b), nil
}

// Set пишет секрет атомарно, чтобы не оставить половину файла.
func (s *FileStore) Set(ctx context.Context, key, value string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p, err := s.path(key)
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(value), 0o600); err != nil {
		return fmt.Errorf("secrets: запись: %w", err)
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("secrets: переименование: %w", err)
	}
	return nil
}

// Delete удаляет секрет. Отсутствие ключа не считается ошибкой.
func (s *FileStore) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p, err := s.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("secrets: удаление: %w", err)
	}
	return nil
}

// path проверяет ключ и отдаёт путь к файлу.
func (s *FileStore) path(key string) (string, error) {
	if key == "" || key == "." || key == ".." || strings.ContainsAny(key, `/\:`) {
		return "", fmt.Errorf("secrets: недопустимый ключ %q", key)
	}
	return filepath.Join(s.dir, key+".secret"), nil
}
