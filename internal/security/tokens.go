package security

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

// RandomToken криптостойкая строка для сессий и CSRF.
func RandomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("security: случайные байты: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// HashToken хеш токена для хранения в базе: сам токен в базу не пишем.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Equal сравнивает строки за постоянное время.
func Equal(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// PasswordCheckValue значение, которым проверяется мастер-пароль.
const PasswordCheckValue = "mail2one:master-password-check"
