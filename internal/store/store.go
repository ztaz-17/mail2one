// Package store хранилище SQLite и миграции схемы.
//
// SQLite держит одного писателя. Писать разрешено только ядру и только
// короткими транзакциями. Остальные модули читают через отдельный пул
// соединений только для чтения.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// Store доступ к базе: одно соединение на запись и пул на чтение.
type Store struct {
	db      *sql.DB
	read    *sql.DB
	writeMu sync.Mutex
}

type txContextKey struct{}

// txFromContext достаёт открытую транзакцию, если вызов идёт внутри WithTx.
func txFromContext(ctx context.Context) *sql.Tx {
	tx, _ := ctx.Value(txContextKey{}).(*sql.Tx)
	return tx
}

// WithTx объединяет несколько операций store в одну транзакцию. Вложенные
// вызовы store-методов с этим ctx присоединяются к ней, поэтому локальное
// изменение, запись в очередь и событие коммитятся атомарно.
func (s *Store) WithTx(ctx context.Context, fn func(context.Context) error) error {
	if txFromContext(ctx) != nil {
		return fn(ctx)
	}
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		return fn(context.WithValue(ctx, txContextKey{}, tx))
	})
}

// readQueryer возвращает транзакцию для чтения собственных незакоммиченных
// изменений, если она есть, иначе обычный пул чтения.
type readQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *Store) reader(ctx context.Context) readQueryer {
	if tx := txFromContext(ctx); tx != nil {
		return tx
	}
	return s.read
}

const schemaVersion = "18"

const schema = `
CREATE TABLE IF NOT EXISTS meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS accounts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	email TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL DEFAULT '',
	allow_external_images INTEGER NOT NULL DEFAULT 1,
	imap_host TEXT NOT NULL,
	imap_port INTEGER NOT NULL,
	imap_security TEXT NOT NULL DEFAULT 'ssl',
	imap_user TEXT NOT NULL,
	imap_secret TEXT NOT NULL DEFAULT '',
	smtp_host TEXT NOT NULL,
	smtp_port INTEGER NOT NULL,
	smtp_security TEXT NOT NULL DEFAULT 'ssl',
	smtp_user TEXT NOT NULL,
	smtp_secret TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS folders (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	delimiter TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL DEFAULT '',
	manual_role INTEGER NOT NULL DEFAULT 0,
	uid_validity INTEGER NOT NULL DEFAULT 0,
	last_uid INTEGER NOT NULL DEFAULT 0,
	total_cnt INTEGER NOT NULL DEFAULT 0,
	unread_cnt INTEGER NOT NULL DEFAULT 0,
	synced_at INTEGER,
	UNIQUE(account_id, name)
);

CREATE TABLE IF NOT EXISTS messages (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id INTEGER NOT NULL,
	folder_id INTEGER NOT NULL REFERENCES folders(id) ON DELETE CASCADE,
	uid INTEGER NOT NULL,
	message_id TEXT NOT NULL DEFAULT '',
	subject TEXT NOT NULL DEFAULT '',
	from_name TEXT NOT NULL DEFAULT '',
	from_addr TEXT NOT NULL DEFAULT '',
	to_addrs TEXT NOT NULL DEFAULT '',
	msg_date INTEGER NOT NULL DEFAULT 0,
	internal_date INTEGER NOT NULL DEFAULT 0,
	size INTEGER NOT NULL DEFAULT 0,
	seen INTEGER NOT NULL DEFAULT 0,
	flagged INTEGER NOT NULL DEFAULT 0,
	answered INTEGER NOT NULL DEFAULT 0,
	draft INTEGER NOT NULL DEFAULT 0,
	has_attach INTEGER NOT NULL DEFAULT 0,
	snippet TEXT NOT NULL DEFAULT '',
	snoozed_until INTEGER NOT NULL DEFAULT 0,
	UNIQUE(folder_id, uid)
);

CREATE INDEX IF NOT EXISTS messages_list_idx ON messages(folder_id, msg_date DESC, id DESC);
CREATE INDEX IF NOT EXISTS messages_uid_idx ON messages(folder_id, uid);

CREATE TABLE IF NOT EXISTS bodies (
	message_id INTEGER PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
	raw BLOB NOT NULL
);

CREATE TABLE IF NOT EXISTS events (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	type TEXT NOT NULL,
	payload TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS events_created_idx ON events(created_at);

CREATE TABLE IF NOT EXISTS action_queue (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id INTEGER NOT NULL,
	kind TEXT NOT NULL,
	payload TEXT NOT NULL DEFAULT '{}',
	attempts INTEGER NOT NULL DEFAULT 0,
	next_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS action_queue_due_idx ON action_queue(next_at, id);

CREATE TABLE IF NOT EXISTS sessions (
	id TEXT PRIMARY KEY,
	csrf TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS account_oauth (
	account_id INTEGER PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
	provider TEXT NOT NULL,
	refresh_token TEXT NOT NULL DEFAULT '',
	access_token TEXT NOT NULL DEFAULT '',
	expires_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS oauth_states (
	state TEXT PRIMARY KEY,
	provider TEXT NOT NULL,
	verifier TEXT NOT NULL,
	redirect_uri TEXT NOT NULL,
	account_id INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS file_folders (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	parent_id INTEGER NOT NULL DEFAULT 0,
	name TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	UNIQUE(parent_id, name)
);

CREATE TABLE IF NOT EXISTS files (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	folder_id INTEGER NOT NULL DEFAULT 0,
	name TEXT NOT NULL,
	size INTEGER NOT NULL DEFAULT 0,
	mime TEXT NOT NULL DEFAULT 'application/octet-stream',
	blob TEXT NOT NULL UNIQUE,
	sha256 TEXT NOT NULL DEFAULT '',
	retention_days INTEGER NOT NULL DEFAULT -1,
	deleted_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	UNIQUE(folder_id, name)
);

CREATE INDEX IF NOT EXISTS files_folder_idx ON files(folder_id, name);
CREATE INDEX IF NOT EXISTS file_folders_parent_idx ON file_folders(parent_id, name);

CREATE TABLE IF NOT EXISTS file_links (
	token TEXT PRIMARY KEY,
	file_id INTEGER NOT NULL REFERENCES files(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS file_links_file_idx ON file_links(file_id);

CREATE TABLE IF NOT EXISTS labels (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	keyword TEXT NOT NULL,
	name TEXT NOT NULL,
	color TEXT NOT NULL DEFAULT 'blue',
	system_key TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	UNIQUE(keyword)
);

CREATE TABLE IF NOT EXISTS drafts (
	message_id TEXT PRIMARY KEY,
	account_id INTEGER NOT NULL,
	from_name TEXT NOT NULL DEFAULT '',
	from_addr TEXT NOT NULL,
	to_addrs TEXT NOT NULL,
	cc_addrs TEXT NOT NULL DEFAULT '',
	bcc_addrs TEXT NOT NULL DEFAULT '',
	subject TEXT NOT NULL DEFAULT '',
	raw BLOB NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS outbox (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	message_id TEXT NOT NULL UNIQUE,
	account_id INTEGER NOT NULL,
	from_addr TEXT NOT NULL,
	recipients TEXT NOT NULL,
	scheduled_at INTEGER NOT NULL,
	attempts INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'pending',
	last_error TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS message_labels (
	message_id INTEGER NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
	label_id INTEGER NOT NULL REFERENCES labels(id) ON DELETE CASCADE,
	PRIMARY KEY(message_id, label_id)
);

CREATE INDEX IF NOT EXISTS message_labels_label_idx ON message_labels(label_id, message_id);

CREATE TABLE IF NOT EXISTS virtual_folders (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	rules TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	position INTEGER NOT NULL DEFAULT 0
);

CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(
	message_id UNINDEXED,
	subject,
	body,
	from_name,
	from_addr,
	tokenize = 'unicode61'
);

CREATE TABLE IF NOT EXISTS rules (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	account_id INTEGER NOT NULL DEFAULT 0,
	stop INTEGER NOT NULL DEFAULT 0,
	conditions TEXT NOT NULL,
	actions TEXT NOT NULL,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS rule_runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	rule_id INTEGER NOT NULL REFERENCES rules(id) ON DELETE CASCADE,
	message_id INTEGER NOT NULL,
	applied_at INTEGER NOT NULL,
	UNIQUE(rule_id, message_id)
);

CREATE INDEX IF NOT EXISTS rule_runs_rule_idx ON rule_runs(rule_id, message_id);

CREATE TABLE IF NOT EXISTS auto_replies (
	message_id INTEGER PRIMARY KEY,
	sender TEXT NOT NULL DEFAULT '',
	replied_at INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS auto_replies_sender_idx ON auto_replies(sender, replied_at);

CREATE TABLE IF NOT EXISTS list_filters (
	message_id INTEGER PRIMARY KEY,
	processed_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS awaiting_replies (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	message_id TEXT NOT NULL UNIQUE,
	account_id INTEGER NOT NULL,
	recipients TEXT NOT NULL DEFAULT '',
	subject TEXT NOT NULL DEFAULT '',
	thread_key TEXT NOT NULL DEFAULT '',
	sent_at INTEGER NOT NULL,
	reminded_at INTEGER NOT NULL DEFAULT 0,
	replied_at INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS awaiting_replies_sent_idx ON awaiting_replies(sent_at);

CREATE TABLE IF NOT EXISTS journal (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at INTEGER NOT NULL,
	kind TEXT NOT NULL,
	account_id INTEGER NOT NULL DEFAULT 0,
	message TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS journal_at_idx ON journal(at DESC, id DESC);
`

// Open открывает базу, включает WAL и применяет миграции.
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("store: каталог данных: %w", err)
	}
	path := filepath.Join(dataDir, "mail2one.db")
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)" +
		"&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: открытие: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: ping: %w", err)
	}
	readDSN := "file:" + path + "?mode=ro&_pragma=busy_timeout(5000)"
	read, err := sql.Open("sqlite", readDSN)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: открытие на чтение: %w", err)
	}
	read.SetMaxOpenConns(8)

	s := &Store{db: db, read: read}
	if err := s.migrate(); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

// OpenReadOnly открывает существующую базу только на чтение для web-процесса.
// Миграции не запускаются: схемой владеет core. Запись через такой Store
// невозможна на уровне SQLite.
func OpenReadOnly(dataDir string) (*Store, error) {
	path := filepath.Join(dataDir, "mail2one.db")
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("store: база не найдена: %w", err)
	}
	dsn := "file:" + path + "?mode=ro&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: открытие только на чтение: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: ping только на чтение: %w", err)
	}
	read, err := sql.Open("sqlite", dsn)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: пул чтения: %w", err)
	}
	read.SetMaxOpenConns(8)
	return &Store{db: db, read: read}, nil
}

// Close закрывает оба пула.
func (s *Store) Close() error {
	err1 := s.db.Close()
	err2 := s.read.Close()
	if err1 != nil {
		return err1
	}
	return err2
}

func (s *Store) migrate() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("store: миграция: %w", err)
	}
	if err := s.ensureAccountColumn(ctx, "color", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.ensureAccountColumn(ctx, "enabled", "INTEGER NOT NULL DEFAULT 1"); err != nil {
		return err
	}
	if err := s.ensureAccountColumn(ctx, "allow_external_images", "INTEGER NOT NULL DEFAULT 1"); err != nil {
		return err
	}
	if err := s.ensureFolderColumn(ctx, "manual_role", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureLabelColumn(ctx, "system_key", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "messages", "snoozed_until", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "drafts", "cc_addrs", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "files", "retention_days", "INTEGER NOT NULL DEFAULT -1"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "files", "deleted_at", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "drafts", "bcc_addrs", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "rules", "position", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE rules SET position = id WHERE position = 0"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "virtual_folders", "position", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.initVirtualPositions(ctx); err != nil {
		return err
	}
	if err := s.ensureImageProxyKey(ctx); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx,
		"INSERT INTO meta(key, value) VALUES('schema_version', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value",
		schemaVersion); err != nil {
		return fmt.Errorf("store: версия схемы: %w", err)
	}
	return nil
}

// initVirtualPositions один раз задаёт порядок старым общим папкам: сохраняем
// прежний вид (по имени), чтобы обновление не перетасовало дерево.
func (s *Store) initVirtualPositions(ctx context.Context) error {
	var total, placed int
	if err := s.db.QueryRowContext(ctx,
		"SELECT COUNT(*), COALESCE(SUM(CASE WHEN position > 0 THEN 1 ELSE 0 END), 0) FROM virtual_folders").
		Scan(&total, &placed); err != nil {
		return fmt.Errorf("store: порядок общих папок: %w", err)
	}
	if total == 0 || placed > 0 {
		return nil
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM virtual_folders ORDER BY name COLLATE NOCASE, id")
	if err != nil {
		return fmt.Errorf("store: порядок общих папок: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return fmt.Errorf("store: порядок общих папок: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("store: порядок общих папок: %w", err)
	}
	_ = rows.Close()
	for i, id := range ids {
		if _, err := s.db.ExecContext(ctx, "UPDATE virtual_folders SET position = ? WHERE id = ?", i+1, id); err != nil {
			return fmt.Errorf("store: порядок общих папок: %w", err)
		}
	}
	return nil
}

// ensureAccountColumn добавляет колонку в старые базы.
func (s *Store) ensureAccountColumn(ctx context.Context, column, definition string) error {
	rows, err := s.db.QueryContext(ctx, "PRAGMA table_info(accounts)")
	if err != nil {
		return fmt.Errorf("store: колонки ящиков: %w", err)
	}
	hasColor := false
	for rows.Next() {
		var (
			cid     int
			name    string
			ctype   string
			notnull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return fmt.Errorf("store: колонки ящиков: %w", err)
		}
		if name == column {
			hasColor = true
		}
	}
	_ = rows.Close()
	if hasColor {
		return nil
	}
	if _, err := s.db.ExecContext(ctx,
		"ALTER TABLE accounts ADD COLUMN "+column+" "+definition); err != nil {
		return fmt.Errorf("store: добавление колонки ящика: %w", err)
	}
	return nil
}

// ensureFolderColumn добавляет колонку в старые базы папок.
func (s *Store) ensureFolderColumn(ctx context.Context, column, definition string) error {
	return s.ensureColumn(ctx, "folders", column, definition)
}

func (s *Store) ensureColumn(ctx context.Context, table, column, definition string) error {
	rows, err := s.db.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return fmt.Errorf("store: колонки %s: %w", table, err)
	}
	found := false
	for rows.Next() {
		var (
			cid     int
			name    string
			ctype   string
			notnull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return fmt.Errorf("store: колонки %s: %w", table, err)
		}
		if name == column {
			found = true
		}
	}
	_ = rows.Close()
	if found {
		return nil
	}
	if _, err := s.db.ExecContext(ctx,
		"ALTER TABLE "+table+" ADD COLUMN "+column+" "+definition); err != nil {
		return fmt.Errorf("store: добавление колонки %s: %w", table, err)
	}
	return nil
}

// ensureLabelColumn добавляет колонку в старые базы меток.
func (s *Store) ensureLabelColumn(ctx context.Context, column, definition string) error {
	return s.ensureColumn(ctx, "labels", column, definition)
}

// withWrite выполняет функцию в транзакции одного писателя. Если контекст
// уже несёт транзакцию WithTx, операция идёт внутри неё без нового lock.
func (s *Store) withWrite(ctx context.Context, fn func(tx *sql.Tx) error) error {
	if tx := txFromContext(ctx); tx != nil {
		return fn(tx)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: транзакция: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit: %w", err)
	}
	return nil
}

// GetMeta читает значение из служебной таблицы.
func (s *Store) GetMeta(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := s.read.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: meta %s: %w", key, err)
	}
	return value, true, nil
}

// SetMeta пишет значение в служебную таблицу.
func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value",
			key, value)
		if err != nil {
			return fmt.Errorf("store: запись meta %s: %w", key, err)
		}
		return nil
	})
}

// DeleteMeta удаляет ключ служебной таблицы.
func (s *Store) DeleteMeta(ctx context.Context, key string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM meta WHERE key = ?", key); err != nil {
			return fmt.Errorf("store: удаление meta %s: %w", key, err)
		}
		return nil
	})
}

// CreateSession сохраняет сессию по хешу токена.
func (s *Store) CreateSession(ctx context.Context, id, csrf string, expires time.Time) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO sessions(id, csrf, created_at, expires_at) VALUES(?, ?, ?, ?)",
			id, csrf, time.Now().Unix(), expires.Unix())
		if err != nil {
			return fmt.Errorf("store: сессия: %w", err)
		}
		return nil
	})
}

// GetSession читает сессию по хешу токена.
func (s *Store) GetSession(ctx context.Context, id string) (csrf string, expires time.Time, ok bool, err error) {
	var exp int64
	err = s.read.QueryRowContext(ctx, "SELECT csrf, expires_at FROM sessions WHERE id = ?", id).Scan(&csrf, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, false, nil
	}
	if err != nil {
		return "", time.Time{}, false, fmt.Errorf("store: сессия: %w", err)
	}
	return csrf, time.Unix(exp, 0), true, nil
}

// DeleteSession удаляет одну сессию.
func (s *Store) DeleteSession(ctx context.Context, id string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE id = ?", id)
		return err
	})
}

// DeleteAllSessions удаляет все сессии, например при смене пароля.
func (s *Store) DeleteAllSessions(ctx context.Context) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM sessions")
		return err
	})
}

// DeleteExpiredSessions чистит просроченные сессии.
func (s *Store) DeleteExpiredSessions(ctx context.Context) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at < ?", time.Now().Unix())
		return err
	})
}

// ensureImageProxyKey создаёт ключ подписи ссылок локального прокси картинок.
// Ключ лежит в meta: его читают и core (подпись), и web (проверка и загрузка).
func (s *Store) ensureImageProxyKey(ctx context.Context) error {
	var value string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = 'image_proxy_key'").Scan(&value)
	if err == nil && len(value) >= 32 {
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("store: ключ прокси картинок: %w", err)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Errorf("store: генерация ключа прокси картинок: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		"INSERT INTO meta(key, value) VALUES('image_proxy_key', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		hex.EncodeToString(raw)); err != nil {
		return fmt.Errorf("store: сохранение ключа прокси картинок: %w", err)
	}
	return nil
}

// GetImageProxyKey возвращает ключ подписи ссылок прокси картинок.
func (s *Store) GetImageProxyKey(ctx context.Context) ([]byte, error) {
	var value string
	err := s.reader(ctx).QueryRowContext(ctx, "SELECT value FROM meta WHERE key = 'image_proxy_key'").Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: ключ прокси картинок: %w", err)
	}
	key, err := hex.DecodeString(value)
	if err != nil || len(key) == 0 {
		return nil, errors.New("store: ключ прокси картинок повреждён")
	}
	return key, nil
}
