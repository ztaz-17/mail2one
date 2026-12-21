package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Folder папка ящика.
type Folder struct {
	ID          int64
	AccountID   int64
	Name        string
	Delimiter   string
	Role        string
	ManualRole  bool
	UIDValidity uint32
	LastUID     uint32
	Total       int
	Unread      int
	SyncedAt    time.Time
}

// Message письмо для списка и чтения. Тело хранится отдельно.
type Message struct {
	ID         int64
	AccountID  int64
	FolderID   int64
	UID        uint32
	MessageID  string
	Subject    string
	FromName   string
	FromAddr   string
	ToAddrs    string
	Date       time.Time
	InternalAt time.Time
	Size       int64
	Seen       bool
	Flagged    bool
	Answered   bool
	Draft      bool
	HasAttach  bool
	Snippet    string
	HasBody    bool
	FolderName string
	FolderRole string
}

// UpsertFolder создаёт или обновляет папку. При смене UIDVALIDITY письма
// папки сбрасываются: сервер их перенумеровал, старые UID больше не значат.
func (s *Store) UpsertFolder(ctx context.Context, f Folder) (int64, error) {
	var id int64
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		var oldValidity uint32
		err := tx.QueryRowContext(ctx,
			"SELECT id, uid_validity FROM folders WHERE account_id = ? AND name = ?",
			f.AccountID, f.Name).Scan(&id, &oldValidity)
		if errors.Is(err, sql.ErrNoRows) {
			res, ierr := tx.ExecContext(ctx, `
INSERT INTO folders(account_id, name, delimiter, role, uid_validity, last_uid)
VALUES(?, ?, ?, ?, ?, 0)`, f.AccountID, f.Name, f.Delimiter, f.Role, f.UIDValidity)
			if ierr != nil {
				return fmt.Errorf("store: папка: %w", ierr)
			}
			id, ierr = res.LastInsertId()
			return ierr
		}
		if err != nil {
			return fmt.Errorf("store: папка: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE folders SET delimiter = ?, role = CASE WHEN manual_role = 1 THEN role ELSE ? END, uid_validity = ? WHERE id = ?",
			f.Delimiter, f.Role, f.UIDValidity, id); err != nil {
			return fmt.Errorf("store: папка: %w", err)
		}
		if oldValidity != 0 && f.UIDValidity != 0 && oldValidity != f.UIDValidity {
			if _, err := tx.ExecContext(ctx, `DELETE FROM messages_fts WHERE CAST(message_id AS INTEGER) IN (SELECT id FROM messages WHERE folder_id = ?)`, id); err != nil {
				return fmt.Errorf("store: сброс индекса папки: %w", err)
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM messages WHERE folder_id = ?", id); err != nil {
				return fmt.Errorf("store: сброс папки: %w", err)
			}
			if _, err := tx.ExecContext(ctx, "UPDATE folders SET last_uid = 0 WHERE id = ?", id); err != nil {
				return fmt.Errorf("store: сброс uid: %w", err)
			}
		}
		return nil
	})
	return id, err
}

// SetFolderRole назначает роль папке вручную и снимает эту роль с других.
func (s *Store) SetFolderRole(ctx context.Context, id int64, role string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		folder, err := tx.QueryContext(ctx, "SELECT account_id FROM folders WHERE id = ?", id)
		if err != nil {
			return fmt.Errorf("store: роль папки: %w", err)
		}
		var accountID int64
		ok := folder.Next()
		if ok {
			if err := folder.Scan(&accountID); err != nil {
				_ = folder.Close()
				return fmt.Errorf("store: роль папки: %w", err)
			}
		}
		_ = folder.Close()
		if !ok {
			return ErrNotFound
		}
		if role != "" {
			if _, err := tx.ExecContext(ctx,
				"UPDATE folders SET role = '', manual_role = 0 WHERE account_id = ? AND role = ? AND id <> ?",
				accountID, role, id); err != nil {
				return fmt.Errorf("store: роль папки: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE folders SET role = ?, manual_role = ? WHERE id = ?",
			role, boolInt(role != ""), id); err != nil {
			return fmt.Errorf("store: роль папки: %w", err)
		}
		return nil
	})
}

// UpdateFolderName переименовывает папку локально.
func (s *Store) UpdateFolderName(ctx context.Context, id int64, name string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE folders SET name = ? WHERE id = ?", name, id)
		if err != nil {
			return fmt.Errorf("store: переименование папки: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// DeleteFolderLocal удаляет папку и её письма из локальной копии.
func (s *Store) DeleteFolderLocal(ctx context.Context, id int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
DELETE FROM messages_fts WHERE CAST(message_id AS INTEGER) IN (SELECT id FROM messages WHERE folder_id = ?)`, id); err != nil {
			return fmt.Errorf("store: индекс папки: %w", err)
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM folders WHERE id = ?", id)
		if err != nil {
			return fmt.Errorf("store: удаление папки: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// UpdateFolderState сохраняет позицию синхронизации и счётчики.
func (s *Store) UpdateFolderState(ctx context.Context, id int64, lastUID uint32, total, unread int) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
UPDATE folders SET last_uid = ?, total_cnt = ?, unread_cnt = ?, synced_at = ? WHERE id = ?`,
			lastUID, total, unread, time.Now().Unix(), id)
		if err != nil {
			return fmt.Errorf("store: состояние папки: %w", err)
		}
		return nil
	})
}

// ListFolders отдаёт папки ящика.
func (s *Store) ListFolders(ctx context.Context, accountID int64) ([]Folder, error) {
	rows, err := s.read.QueryContext(ctx, `
SELECT id, account_id, name, delimiter, role, manual_role, uid_validity, last_uid, total_cnt, unread_cnt, COALESCE(synced_at, 0)
FROM folders WHERE account_id = ? ORDER BY id`, accountID)
	if err != nil {
		return nil, fmt.Errorf("store: список папок: %w", err)
	}
	defer rows.Close()
	var out []Folder
	for rows.Next() {
		var f Folder
		var synced int64
		var manual int
		if err := rows.Scan(&f.ID, &f.AccountID, &f.Name, &f.Delimiter, &f.Role, &manual, &f.UIDValidity,
			&f.LastUID, &f.Total, &f.Unread, &synced); err != nil {
			return nil, fmt.Errorf("store: чтение папки: %w", err)
		}
		f.ManualRole = manual != 0
		if synced > 0 {
			f.SyncedAt = time.Unix(synced, 0)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// GetFolder отдаёт папку по id.
func (s *Store) GetFolder(ctx context.Context, id int64) (Folder, error) {
	var f Folder
	var synced int64
	var manual int
	err := s.reader(ctx).QueryRowContext(ctx, `
SELECT id, account_id, name, delimiter, role, manual_role, uid_validity, last_uid, total_cnt, unread_cnt, COALESCE(synced_at, 0)
FROM folders WHERE id = ?`, id).Scan(&f.ID, &f.AccountID, &f.Name, &f.Delimiter, &f.Role, &manual,
		&f.UIDValidity, &f.LastUID, &f.Total, &f.Unread, &synced)
	if errors.Is(err, sql.ErrNoRows) {
		return Folder{}, ErrNotFound
	}
	if err != nil {
		return Folder{}, fmt.Errorf("store: папка %d: %w", id, err)
	}
	f.ManualRole = manual != 0
	if synced > 0 {
		f.SyncedAt = time.Unix(synced, 0)
	}
	return f, nil
}

// UpsertMessage создаёт или обновляет письмо по (папка, UID) и возвращает id.
// Тело и сниппет не трогает: они обновляются отдельно через SetBody.
func (s *Store) UpsertMessage(ctx context.Context, m Message) (int64, error) {
	var id int64
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx,
			"SELECT id FROM messages WHERE folder_id = ? AND uid = ?", m.FolderID, m.UID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			res, ierr := tx.ExecContext(ctx, `
INSERT INTO messages(account_id, folder_id, uid, message_id, subject, from_name, from_addr, to_addrs,
	msg_date, internal_date, size, seen, flagged, answered, draft)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				m.AccountID, m.FolderID, m.UID, m.MessageID, m.Subject, m.FromName, m.FromAddr, m.ToAddrs,
				m.Date.Unix(), m.InternalAt.Unix(), m.Size, boolInt(m.Seen), boolInt(m.Flagged),
				boolInt(m.Answered), boolInt(m.Draft))
			if ierr != nil {
				return fmt.Errorf("store: письмо: %w", ierr)
			}
			id, ierr = res.LastInsertId()
			return ierr
		}
		if err != nil {
			return fmt.Errorf("store: письмо: %w", err)
		}
		_, err = tx.ExecContext(ctx, `
UPDATE messages SET message_id = ?, subject = ?, from_name = ?, from_addr = ?, to_addrs = ?,
	msg_date = ?, internal_date = ?, size = ?, seen = ?, flagged = ?, answered = ?, draft = ?
WHERE id = ?`,
			m.MessageID, m.Subject, m.FromName, m.FromAddr, m.ToAddrs, m.Date.Unix(), m.InternalAt.Unix(),
			m.Size, boolInt(m.Seen), boolInt(m.Flagged), boolInt(m.Answered), boolInt(m.Draft), id)
		if err != nil {
			return fmt.Errorf("store: письмо: %w", err)
		}
		return nil
	})
	return id, err
}

// SetBody сохраняет сырое письмо и обновляет сниппет и признак вложения.
func (s *Store) SetBody(ctx context.Context, messageID int64, raw []byte, snippet string, hasAttach bool) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO bodies(message_id, raw) VALUES(?, ?) ON CONFLICT(message_id) DO UPDATE SET raw = excluded.raw`,
			messageID, raw); err != nil {
			return fmt.Errorf("store: тело письма: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE messages SET snippet = ?, has_attach = ? WHERE id = ?",
			snippet, boolInt(hasAttach), messageID); err != nil {
			return fmt.Errorf("store: сниппет: %w", err)
		}
		return nil
	})
}

// ListMessages отдаёт страницу писем папки, новые сверху.
// beforeID = 0 начинает с первой страницы.
const messageListSelect = `
SELECT m.id, m.account_id, m.folder_id, m.uid, m.message_id, m.subject, m.from_name, m.from_addr,
	m.to_addrs, m.msg_date, m.internal_date, m.size, m.seen, m.flagged, m.answered, m.draft,
	m.has_attach, m.snippet, b.message_id IS NOT NULL, f.name, f.role
FROM messages m
JOIN folders f ON f.id = m.folder_id
LEFT JOIN bodies b ON b.message_id = m.id`

// ListMessages отдаёт страницу писем папки, новые сверху.
// beforeDate/beforeID = 0 начинает с первой страницы.
func (s *Store) ListMessages(ctx context.Context, folderID, beforeDate, beforeID int64, limit int) ([]Message, error) {
	query := messageListSelect + " WHERE m.folder_id = ? AND (m.snoozed_until = 0 OR m.snoozed_until <= CAST(strftime('%s','now') AS INTEGER))"
	args := []any{folderID}
	if beforeID > 0 {
		query += paginationCondition("m", beforeDate, beforeID)
		args = append(args, paginationArgs(beforeDate, beforeID)...)
	}
	query += " ORDER BY m.msg_date DESC, m.id DESC LIMIT ?"
	args = append(args, limit)
	return s.queryMessages(ctx, query, args...)
}

// ListAccountMessages отдаёт все письма ящика из всех папок: нужно для
// полного дерева переписки по References/In-Reply-To. Сортировка по дате
// письма, затем по id.
func (s *Store) ListAccountMessages(ctx context.Context, accountID int64) ([]Message, error) {
	query := messageListSelect + " WHERE m.account_id = ? ORDER BY m.msg_date ASC, m.id ASC"
	return s.queryMessages(ctx, query, accountID)
}

// ListMessagesByLabel отдаёт страницу писем с меткой из всех папок.
func (s *Store) ListMessagesByLabel(ctx context.Context, labelID, beforeDate, beforeID int64, limit int) ([]Message, error) {
	query := messageListSelect + " JOIN message_labels ml ON ml.message_id = m.id WHERE ml.label_id = ? AND (m.snoozed_until = 0 OR m.snoozed_until <= CAST(strftime('%s','now') AS INTEGER))"
	args := []any{labelID}
	if beforeID > 0 {
		query += paginationCondition("m", beforeDate, beforeID)
		args = append(args, paginationArgs(beforeDate, beforeID)...)
	}
	query += " ORDER BY m.msg_date DESC, m.id DESC LIMIT ?"
	args = append(args, limit)
	return s.queryMessages(ctx, query, args...)
}

func (s *Store) queryMessages(ctx context.Context, query string, args ...any) ([]Message, error) {
	rows, err := s.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: список писем: %w", err)
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		var date, internal int64
		if err := rows.Scan(&m.ID, &m.AccountID, &m.FolderID, &m.UID, &m.MessageID, &m.Subject,
			&m.FromName, &m.FromAddr, &m.ToAddrs, &date, &internal, &m.Size, &m.Seen, &m.Flagged,
			&m.Answered, &m.Draft, &m.HasAttach, &m.Snippet, &m.HasBody, &m.FolderName, &m.FolderRole); err != nil {
			return nil, fmt.Errorf("store: чтение письма: %w", err)
		}
		if date > 0 {
			m.Date = time.Unix(date, 0)
		}
		if internal > 0 {
			m.InternalAt = time.Unix(internal, 0)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) GetMessage(ctx context.Context, id int64) (Message, error) {
	var m Message
	var date, internal int64
	err := s.read.QueryRowContext(ctx, `
SELECT m.id, m.account_id, m.folder_id, m.uid, m.message_id, m.subject, m.from_name, m.from_addr,
	m.to_addrs, m.msg_date, m.internal_date, m.size, m.seen, m.flagged, m.answered, m.draft,
	m.has_attach, m.snippet, b.message_id IS NOT NULL
FROM messages m LEFT JOIN bodies b ON b.message_id = m.id
WHERE m.id = ?`, id).Scan(&m.ID, &m.AccountID, &m.FolderID, &m.UID, &m.MessageID, &m.Subject,
		&m.FromName, &m.FromAddr, &m.ToAddrs, &date, &internal, &m.Size, &m.Seen, &m.Flagged,
		&m.Answered, &m.Draft, &m.HasAttach, &m.Snippet, &m.HasBody)
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, ErrNotFound
	}
	if err != nil {
		return Message{}, fmt.Errorf("store: письмо %d: %w", id, err)
	}
	if date > 0 {
		m.Date = time.Unix(date, 0)
	}
	if internal > 0 {
		m.InternalAt = time.Unix(internal, 0)
	}
	return m, nil
}

// GetBody отдаёт сырое письмо.
func (s *Store) GetBody(ctx context.Context, messageID int64) ([]byte, error) {
	var raw []byte
	err := s.read.QueryRowContext(ctx, "SELECT raw FROM bodies WHERE message_id = ?", messageID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: тело письма %d: %w", messageID, err)
	}
	return raw, nil
}

// ListMissingBodies отдаёт письма папки без сохранённого тела.
func (s *Store) ListMissingBodies(ctx context.Context, folderID int64, limit int) ([]Message, error) {
	rows, err := s.reader(ctx).QueryContext(ctx, `
SELECT m.id, m.uid FROM messages m LEFT JOIN bodies b ON b.message_id = m.id
WHERE m.folder_id = ? AND b.message_id IS NULL ORDER BY m.uid LIMIT ?`, folderID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: письма без тела: %w", err)
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.UID); err != nil {
			return nil, fmt.Errorf("store: письмо без тела: %w", err)
		}
		m.FolderID = folderID
		out = append(out, m)
	}
	return out, rows.Err()
}

// ListFolderUIDs отдаёт пары uid и id писем папки.
func (s *Store) ListFolderUIDs(ctx context.Context, folderID int64) (map[uint32]int64, error) {
	rows, err := s.read.QueryContext(ctx,
		"SELECT id, uid FROM messages WHERE folder_id = ?", folderID)
	if err != nil {
		return nil, fmt.Errorf("store: uid папки: %w", err)
	}
	defer rows.Close()
	out := make(map[uint32]int64)
	for rows.Next() {
		var id int64
		var uid uint32
		if err := rows.Scan(&id, &uid); err != nil {
			return nil, fmt.Errorf("store: uid папки: %w", err)
		}
		out[uid] = id
	}
	return out, rows.Err()
}

// RecalcFolderCounts пересчитывает общее число и непрочитанные по письмам.
// AdjustFolderCounts оптимистично меняет счётчики папки, когда письмо уже
// ушло из локальной копии, но ещё не догружено синком в целевую папку.
func (s *Store) AdjustFolderCounts(ctx context.Context, folderID int64, totalDelta, unreadDelta int) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
UPDATE folders SET
	total_cnt = MAX(0, total_cnt + ?),
	unread_cnt = MAX(0, unread_cnt + ?)
WHERE id = ?`, totalDelta, unreadDelta, folderID)
		if err != nil {
			return fmt.Errorf("store: счётчики папки: %w", err)
		}
		return nil
	})
}

func (s *Store) RecalcFolderCounts(ctx context.Context, folderID int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
UPDATE folders SET
	total_cnt = (SELECT COUNT(*) FROM messages WHERE folder_id = ?),
	unread_cnt = (SELECT COUNT(*) FROM messages WHERE folder_id = ? AND seen = 0)
WHERE id = ?`, folderID, folderID, folderID)
		if err != nil {
			return fmt.Errorf("store: счётчики папки: %w", err)
		}
		return nil
	})
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// DeleteMessage удаляет письмо из локальной копии. Тело уходит каскадом.
func (s *Store) DeleteMessage(ctx context.Context, id int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM messages_fts WHERE message_id = ?", id); err != nil {
			return fmt.Errorf("store: удаление из индекса: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM messages WHERE id = ?", id); err != nil {
			return fmt.Errorf("store: удаление письма: %w", err)
		}
		return nil
	})
}

// AddressHistory запись адресов из писем для автодополнения.
type AddressHistory struct {
	FromAddr string
	FromName string
	ToAddrs  string
}

// ListAddressHistory отдаёт последние адреса отправителей и получателей.
func (s *Store) ListAddressHistory(ctx context.Context, limit int) ([]AddressHistory, error) {
	if limit <= 0 || limit > 10000 {
		limit = 5000
	}
	rows, err := s.read.QueryContext(ctx, `
SELECT from_addr, from_name, to_addrs FROM messages
WHERE from_addr <> '' OR to_addrs <> ''
ORDER BY msg_date DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: история адресов: %w", err)
	}
	defer rows.Close()
	out := make([]AddressHistory, 0, limit)
	for rows.Next() {
		var item AddressHistory
		if err := rows.Scan(&item.FromAddr, &item.FromName, &item.ToAddrs); err != nil {
			return nil, fmt.Errorf("store: история адресов: %w", err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// SetSnooze откладывает письмо до указанного времени. Нулевое время снимает отложенность.
func (s *Store) SetSnooze(ctx context.Context, messageID int64, until time.Time) error {
	var value int64
	if !until.IsZero() {
		value = until.Unix()
	}
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE messages SET snoozed_until = ? WHERE id = ?", value, messageID)
		if err != nil {
			return fmt.Errorf("store: отложить письмо: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("store: отложить письмо: %w", err)
		}
		if affected == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ClearExpiredSnoozes возвращает письма, время отложенности которых прошло.
func (s *Store) ClearExpiredSnoozes(ctx context.Context, now time.Time) (int64, error) {
	var count int64
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			"UPDATE messages SET snoozed_until = 0 WHERE snoozed_until > 0 AND snoozed_until <= ?", now.Unix())
		if err != nil {
			return fmt.Errorf("store: возврат отложенных: %w", err)
		}
		count, err = res.RowsAffected()
		if err != nil {
			return fmt.Errorf("store: возврат отложенных: %w", err)
		}
		return nil
	})
	return count, err
}

// ListFolderMessages отдаёт все письма папки для массовых операций.
func (s *Store) ListFolderMessages(ctx context.Context, folderID int64, limit int) ([]Message, error) {
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	query := messageListSelect + " WHERE m.folder_id = ? ORDER BY m.id ASC LIMIT ?"
	return s.queryMessages(ctx, query, folderID, limit)
}

// EnvelopeHeader тема и имя отправителя, которым нужно декодирование:
// encoded-word (RFC 2047) или экранированные кавычки из quoted-string.
type EnvelopeHeader struct {
	ID       int64
	Subject  string
	FromName string
}

// ListEnvelopeHeadersToNormalize отдаёт письма, у которых тема или имя
// отправителя остались закодированными: старые клиенты/рассылки шлют
// KOI8-R, windows-1251, а IMAP ENVELOPE может отдавать имя с \" внутри.
func (s *Store) ListEnvelopeHeadersToNormalize(ctx context.Context) ([]EnvelopeHeader, error) {
	rows, err := s.read.QueryContext(ctx, `
SELECT id, subject, from_name FROM messages
WHERE subject LIKE '=?%' OR from_name LIKE '=?%' OR instr(from_name, char(92)) > 0
ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: закодированные заголовки: %w", err)
	}
	defer rows.Close()
	var out []EnvelopeHeader
	for rows.Next() {
		var item EnvelopeHeader
		if err := rows.Scan(&item.ID, &item.Subject, &item.FromName); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// UpdateMessageEnvelope обновляет тему и имя отправителя после декодирования.
func (s *Store) UpdateMessageEnvelope(ctx context.Context, id int64, subject, fromName string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			"UPDATE messages SET subject = ?, from_name = ? WHERE id = ?", subject, fromName, id); err != nil {
			return fmt.Errorf("store: тема и отправитель письма %d: %w", id, err)
		}
		return nil
	})
}

// DeleteDraftCopies убирает локальные копии черновика из папки черновиков.
// Нужно после успешной отправки: письмо уже ушло, а строка в «Черновиках»
// не должна ждать следующего синка.
func (s *Store) DeleteDraftCopies(ctx context.Context, folderID int64, messageID string) (int64, error) {
	var removed int64
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT id FROM messages WHERE folder_id = ? AND message_id = ?", folderID, messageID)
		if err != nil {
			return fmt.Errorf("store: копии черновика: %w", err)
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, "DELETE FROM messages_fts WHERE message_id = ?", id); err != nil {
				return fmt.Errorf("store: удаление черновика из индекса: %w", err)
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM messages WHERE id = ?", id); err != nil {
				return fmt.Errorf("store: удаление копии черновика: %w", err)
			}
			removed++
		}
		if removed > 0 {
			if _, err := tx.ExecContext(ctx, `
UPDATE folders SET
	total_cnt = (SELECT COUNT(*) FROM messages WHERE folder_id = ?),
	unread_cnt = (SELECT COUNT(*) FROM messages WHERE folder_id = ? AND seen = 0)
WHERE id = ?`, folderID, folderID, folderID); err != nil {
				return fmt.Errorf("store: счётчики папки после отправки: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return removed, nil
}

// PendingDraftCopy осиротевшая локальная копия черновика с меткой «В ожидании».
type PendingDraftCopy struct {
	ID        int64
	AccountID int64
	FolderID  int64
	MessageID string
}

// ListPendingDraftCopies ищет копии в «Черновиках» с меткой pending, у которых
// уже нет ни черновика, ни очереди отправки: письмо ушло или отправка снята,
// а локальная строка осталась (старая версия, сбой после отправки).
func (s *Store) ListPendingDraftCopies(ctx context.Context) ([]PendingDraftCopy, error) {
	rows, err := s.reader(ctx).QueryContext(ctx, `
SELECT m.id, m.account_id, m.folder_id, m.message_id
FROM messages m
JOIN folders f ON f.id = m.folder_id
JOIN message_labels ml ON ml.message_id = m.id
JOIN labels l ON l.id = ml.label_id
WHERE f.role = 'drafts' AND l.system_key = 'pending'
	AND NOT EXISTS (SELECT 1 FROM drafts d WHERE d.message_id = m.message_id)
	AND NOT EXISTS (SELECT 1 FROM outbox o WHERE o.message_id = m.message_id)
GROUP BY m.id
ORDER BY m.id`)
	if err != nil {
		return nil, fmt.Errorf("store: осиротевшие черновики: %w", err)
	}
	defer rows.Close()
	out := []PendingDraftCopy{}
	for rows.Next() {
		var item PendingDraftCopy
		if err := rows.Scan(&item.ID, &item.AccountID, &item.FolderID, &item.MessageID); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// UpdateMessageMessageID меняет Message-ID локальной строки письма. Нужно,
// когда черновик с тем же Message-ID уже принадлежит другому ящику: запись
// получает новый уникальный ID, а локальная копия в папке «Черновики» должна
// ссылаться на него.
func (s *Store) UpdateMessageMessageID(ctx context.Context, id int64, messageID string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE messages SET message_id = ?, seen = 1 WHERE id = ?", messageID, id); err != nil {
			return fmt.Errorf("store: смена Message-ID письма: %w", err)
		}
		return nil
	})
}
