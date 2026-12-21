package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Account строка таблицы accounts. Секреты лежат зашифрованными.
type Account struct {
	ID                  int64
	Email               string
	Name                string
	Color               string
	Enabled             bool
	AllowExternalImages bool
	IMAPHost            string
	IMAPPort            int
	IMAPSecurity        string
	IMAPUser            string
	IMAPSecret          string
	SMTPHost            string
	SMTPPort            int
	SMTPSecurity        string
	SMTPUser            string
	SMTPSecret          string
	CreatedAt           time.Time
}

// InsertAccount добавляет ящик и возвращает его id.
func (s *Store) InsertAccount(ctx context.Context, a Account) (int64, error) {
	var id int64
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
INSERT INTO accounts(email, name, color, enabled, allow_external_images, imap_host, imap_port, imap_security, imap_user, imap_secret,
	smtp_host, smtp_port, smtp_security, smtp_user, smtp_secret, created_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			a.Email, a.Name, a.Color, boolInt(a.Enabled), boolInt(a.AllowExternalImages), a.IMAPHost, a.IMAPPort, a.IMAPSecurity, a.IMAPUser, a.IMAPSecret,
			a.SMTPHost, a.SMTPPort, a.SMTPSecurity, a.SMTPUser, a.SMTPSecret, time.Now().Unix())
		if err != nil {
			return fmt.Errorf("store: ящик: %w", err)
		}
		id, err = res.LastInsertId()
		if err != nil {
			return fmt.Errorf("store: id ящика: %w", err)
		}
		return nil
	})
	return id, err
}

// ListAccounts отдаёт все ящики.
func (s *Store) ListAccounts(ctx context.Context) ([]Account, error) {
	rows, err := s.read.QueryContext(ctx, `
SELECT id, email, name, color, enabled, allow_external_images, imap_host, imap_port, imap_security, imap_user, imap_secret,
	smtp_host, smtp_port, smtp_security, smtp_user, smtp_secret, created_at
FROM accounts ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: список ящиков: %w", err)
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		var a Account
		var created int64
		var enabled, allowImages int
		if err := rows.Scan(&a.ID, &a.Email, &a.Name, &a.Color, &enabled, &allowImages, &a.IMAPHost, &a.IMAPPort, &a.IMAPSecurity,
			&a.IMAPUser, &a.IMAPSecret, &a.SMTPHost, &a.SMTPPort, &a.SMTPSecurity,
			&a.SMTPUser, &a.SMTPSecret, &created); err != nil {
			return nil, fmt.Errorf("store: чтение ящика: %w", err)
		}
		a.Enabled = enabled != 0
		a.AllowExternalImages = allowImages != 0
		a.CreatedAt = time.Unix(created, 0)
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetAccount отдаёт ящик по id.
func (s *Store) GetAccount(ctx context.Context, id int64) (Account, error) {
	var a Account
	var created int64
	var enabled, allowImages int
	err := s.read.QueryRowContext(ctx, `
SELECT id, email, name, color, enabled, allow_external_images, imap_host, imap_port, imap_security, imap_user, imap_secret,
	smtp_host, smtp_port, smtp_security, smtp_user, smtp_secret, created_at
FROM accounts WHERE id = ?`, id).Scan(&a.ID, &a.Email, &a.Name, &a.Color, &enabled, &allowImages, &a.IMAPHost, &a.IMAPPort,
		&a.IMAPSecurity, &a.IMAPUser, &a.IMAPSecret, &a.SMTPHost, &a.SMTPPort, &a.SMTPSecurity,
		&a.SMTPUser, &a.SMTPSecret, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("store: ящик %d: %w", id, err)
	}
	a.Enabled = enabled != 0
	a.AllowExternalImages = allowImages != 0
	a.CreatedAt = time.Unix(created, 0)
	return a, nil
}

// UpdateAccount обновляет название, цвет, включённость и политику картинок ящика.
func (s *Store) UpdateAccount(ctx context.Context, id int64, name, color string, enabled, allowExternalImages bool) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE accounts SET name = ?, color = ?, enabled = ?, allow_external_images = ? WHERE id = ?", name, color, boolInt(enabled), boolInt(allowExternalImages), id)
		if err != nil {
			return fmt.Errorf("store: ящик: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// UpdateAccountSettings перезаписывает настройки ящика целиком: адрес, имя,
// цвет, серверы и секреты. Нужен для редактирования подключённого ящика.
func (s *Store) UpdateAccountSettings(ctx context.Context, a Account) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
UPDATE accounts SET email = ?, name = ?, color = ?, enabled = ?, allow_external_images = ?,
	imap_host = ?, imap_port = ?, imap_security = ?, imap_user = ?, imap_secret = ?,
	smtp_host = ?, smtp_port = ?, smtp_security = ?, smtp_user = ?, smtp_secret = ?
WHERE id = ?`,
			a.Email, a.Name, a.Color, boolInt(a.Enabled), boolInt(a.AllowExternalImages),
			a.IMAPHost, a.IMAPPort, a.IMAPSecurity, a.IMAPUser, a.IMAPSecret,
			a.SMTPHost, a.SMTPPort, a.SMTPSecurity, a.SMTPUser, a.SMTPSecret,
			a.ID)
		if err != nil {
			return fmt.Errorf("store: настройки ящика: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// UpdateAccountSecrets перезаписывает зашифрованные секреты ящика.
func (s *Store) UpdateAccountSecrets(ctx context.Context, id int64, imapSecret, smtpSecret string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"UPDATE accounts SET imap_secret = ?, smtp_secret = ? WHERE id = ?", imapSecret, smtpSecret, id)
		if err != nil {
			return fmt.Errorf("store: секреты ящика: %w", err)
		}
		return nil
	})
}

// DeleteAccount удаляет ящик, его папки и письма. Полнотекстовый индекс
// и связи меток чистятся каскадом или явно, правила отвязываются от ящика.
func (s *Store) DeleteAccount(ctx context.Context, id int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
DELETE FROM messages_fts WHERE CAST(message_id AS INTEGER) IN (SELECT id FROM messages WHERE account_id = ?)`, id); err != nil {
			return fmt.Errorf("store: индекс ящика: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE rules SET account_id = 0 WHERE account_id = ?", id); err != nil {
			return fmt.Errorf("store: правила ящика: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM account_oauth WHERE account_id = ?", id); err != nil {
			return fmt.Errorf("store: oauth ящика: %w", err)
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM accounts WHERE id = ?", id)
		if err != nil {
			return fmt.Errorf("store: удаление ящика: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ErrNotFound запись не найдена.
var ErrNotFound = errors.New("store: запись не найдена")
