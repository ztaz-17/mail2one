// Package secrets хранит пароли и токены за абстракцией Store.
//
// Основной бэкенд в планах - github.com/zalando/go-keyring:
// Windows Credential Manager, macOS Keychain, Linux Secret Service.
// На headless-сервере работает фолбэк: шифрованные файлы 0600 в каталоге 0700.
// Ключ шифрования выводится из мастер-пароля (см. docs/DECISIONS.md, ADR-012).
package secrets

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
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

// KeyPrefix префикс, из которого выводится ключ шифрования.
// Без пароля используется просто "mail2one_", с паролем - "mail2one_" + пароль.
const KeyPrefix = "mail2one_"

// DeriveKey выводит 32-байтовый ключ из мастер-пароля.
//
// Формула намеренно простая и документирована: SHA-256 от "mail2one_" + пароль.
// Без пароля получается ключ от строки "mail2one_". Это осознанный компромисс
// первого этапа: хаб может стартовать без пароля, как просил владелец.
func DeriveKey(password string) []byte {
	sum := sha256.Sum256([]byte(KeyPrefix + password))
	return sum[:]
}

// Box шифрует короткие секреты AES-256-GCM.
type Box struct {
	aead cipher.AEAD
}

// NewBox создаёт шифр из произвольного ключа: 32 байта или строка (хешируется).
func NewBox(key []byte) (*Box, error) {
	if len(key) == 0 {
		return nil, errors.New("secrets: пустой ключ")
	}
	if len(key) != 32 {
		sum := sha256.Sum256(key)
		key = sum[:]
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secrets: шифр: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secrets: GCM: %w", err)
	}
	return &Box{aead: aead}, nil
}

// Encrypt возвращает base64(nonce||шифротекст). Пустая строка остаётся пустой.
func (b *Box) Encrypt(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("secrets: nonce: %w", err)
	}
	out := b.aead.Seal(nonce, nonce, []byte(plain), nil)
	return base64.StdEncoding.EncodeToString(out), nil
}

// Decrypt расшифровывает значение вида base64(nonce||шифротекст).
func (b *Box) Decrypt(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("secrets: decode: %w", err)
	}
	ns := b.aead.NonceSize()
	if len(raw) < ns+b.aead.Overhead() {
		return "", errors.New("secrets: слишком короткий шифротекст")
	}
	plain, err := b.aead.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", errors.New("secrets: не удалось расшифровать (неверный пароль?)")
	}
	return string(plain), nil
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
