package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// FileFolder папка файлового сервера. parent_id=0 - корень.
type FileFolder struct {
	ID        int64
	ParentID  int64
	Name      string
	CreatedAt time.Time
}

// FileEntry файл в файловом сервере; blob - имя файла в хранилище.
type FileEntry struct {
	ID            int64
	FolderID      int64
	Name          string
	Size          int64
	MIME          string
	Blob          string
	SHA256        string
	RetentionDays int
	DeletedAt     time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

var (
	ErrFileExists         = errors.New("store: файл или папка уже существуют")
	ErrFileFolderNotEmpty = errors.New("store: папка не пуста")
)

// ListFileFolders отдаёт дочерние папки.
func (s *Store) ListFileFolders(ctx context.Context, parentID int64) ([]FileFolder, error) {
	rows, err := s.reader(ctx).QueryContext(ctx, `
SELECT id, parent_id, name, created_at FROM file_folders
WHERE parent_id = ? ORDER BY name COLLATE NOCASE, id`, parentID)
	if err != nil {
		return nil, fmt.Errorf("store: папки файлов: %w", err)
	}
	defer rows.Close()
	out := []FileFolder{}
	for rows.Next() {
		var f FileFolder
		var created int64
		if err := rows.Scan(&f.ID, &f.ParentID, &f.Name, &created); err != nil {
			return nil, fmt.Errorf("store: чтение папки файлов: %w", err)
		}
		f.CreatedAt = time.Unix(created, 0)
		out = append(out, f)
	}
	return out, rows.Err()
}

// GetFileFolder отдаёт папку по id.
func (s *Store) GetFileFolder(ctx context.Context, id int64) (FileFolder, error) {
	var f FileFolder
	var created int64
	err := s.reader(ctx).QueryRowContext(ctx, `
SELECT id, parent_id, name, created_at FROM file_folders WHERE id = ?`, id).
		Scan(&f.ID, &f.ParentID, &f.Name, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return FileFolder{}, ErrNotFound
	}
	if err != nil {
		return FileFolder{}, fmt.Errorf("store: папка файлов %d: %w", id, err)
	}
	f.CreatedAt = time.Unix(created, 0)
	return f, nil
}

// CreateFileFolder создаёт папку; имя уникально среди соседей.
func (s *Store) CreateFileFolder(ctx context.Context, parentID int64, name string) (FileFolder, error) {
	var out FileFolder
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		if parentID > 0 {
			var exists int64
			err := tx.QueryRowContext(ctx, "SELECT id FROM file_folders WHERE id = ?", parentID).Scan(&exists)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return fmt.Errorf("store: родительская папка файлов: %w", err)
			}
		}
		var dup int64
		err := tx.QueryRowContext(ctx,
			"SELECT id FROM file_folders WHERE parent_id = ? AND name = ?", parentID, name).Scan(&dup)
		if err == nil {
			return ErrFileExists
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("store: проверка папки файлов: %w", err)
		}
		now := time.Now().Unix()
		res, err := tx.ExecContext(ctx,
			"INSERT INTO file_folders(parent_id, name, created_at) VALUES(?, ?, ?)", parentID, name, now)
		if err != nil {
			return fmt.Errorf("store: создание папки файлов: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		out = FileFolder{ID: id, ParentID: parentID, Name: name, CreatedAt: time.Unix(now, 0)}
		return nil
	})
	if err != nil {
		return FileFolder{}, err
	}
	return out, nil
}

// RenameFileFolder переименовывает папку.
func (s *Store) RenameFileFolder(ctx context.Context, id int64, name string) (FileFolder, error) {
	var out FileFolder
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		var created int64
		err := tx.QueryRowContext(ctx, "SELECT id, parent_id, name, created_at FROM file_folders WHERE id = ?", id).
			Scan(&out.ID, &out.ParentID, &out.Name, &created)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("store: папка файлов: %w", err)
		}
		out.CreatedAt = time.Unix(created, 0)
		var dup int64
		err = tx.QueryRowContext(ctx,
			"SELECT id FROM file_folders WHERE parent_id = ? AND name = ? AND id <> ?", out.ParentID, name, id).Scan(&dup)
		if err == nil {
			return ErrFileExists
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE file_folders SET name = ? WHERE id = ?", name, id); err != nil {
			return fmt.Errorf("store: переименование папки файлов: %w", err)
		}
		out.Name = name
		return nil
	})
	if err != nil {
		return FileFolder{}, err
	}
	return out, nil
}

// DeleteFileFolder удаляет только пустую папку.
func (s *Store) DeleteFileFolder(ctx context.Context, id int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		var exists int64
		err := tx.QueryRowContext(ctx, "SELECT id FROM file_folders WHERE id = ?", id).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var child int64
		err = tx.QueryRowContext(ctx, "SELECT id FROM file_folders WHERE parent_id = ? LIMIT 1", id).Scan(&child)
		if err == nil {
			return ErrFileFolderNotEmpty
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var file int64
		err = tx.QueryRowContext(ctx, "SELECT id FROM files WHERE folder_id = ? AND deleted_at = 0 LIMIT 1", id).Scan(&file)
		if err == nil {
			return ErrFileFolderNotEmpty
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM file_folders WHERE id = ?", id); err != nil {
			return fmt.Errorf("store: удаление папки файлов: %w", err)
		}
		return nil
	})
}

// ListFiles отдаёт файлы папки.
func (s *Store) ListFiles(ctx context.Context, folderID int64) ([]FileEntry, error) {
	rows, err := s.reader(ctx).QueryContext(ctx, `
SELECT id, folder_id, name, size, mime, blob, sha256, retention_days, deleted_at, created_at, updated_at
FROM files WHERE folder_id = ? AND deleted_at = 0 ORDER BY name COLLATE NOCASE, id`, folderID)
	if err != nil {
		return nil, fmt.Errorf("store: файлы: %w", err)
	}
	defer rows.Close()
	out := []FileEntry{}
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// GetFile отдаёт файл по id.
func (s *Store) GetFile(ctx context.Context, id int64) (FileEntry, error) {
	row := s.reader(ctx).QueryRowContext(ctx, `
SELECT id, folder_id, name, size, mime, blob, sha256, retention_days, deleted_at, created_at, updated_at FROM files WHERE id = ?`, id)
	f, err := scanFile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return FileEntry{}, ErrNotFound
	}
	if err != nil {
		return FileEntry{}, err
	}
	return f, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanFile(row rowScanner) (FileEntry, error) {
	var f FileEntry
	var created, updated, deleted int64
	if err := row.Scan(&f.ID, &f.FolderID, &f.Name, &f.Size, &f.MIME, &f.Blob, &f.SHA256, &f.RetentionDays, &deleted, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return FileEntry{}, err
		}
		return FileEntry{}, fmt.Errorf("store: чтение файла: %w", err)
	}
	if deleted != 0 {
		f.DeletedAt = time.Unix(deleted, 0)
	}
	f.CreatedAt = time.Unix(created, 0)
	f.UpdatedAt = time.Unix(updated, 0)
	return f, nil
}

// CreateFile сохраняет метаданные файла. Имя уникально в папке.
func (s *Store) CreateFile(ctx context.Context, f FileEntry) (FileEntry, error) {
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		if f.FolderID > 0 {
			var exists int64
			err := tx.QueryRowContext(ctx, "SELECT id FROM file_folders WHERE id = ?", f.FolderID).Scan(&exists)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		var dup int64
		err := tx.QueryRowContext(ctx,
			"SELECT id FROM files WHERE folder_id = ? AND name = ?", f.FolderID, f.Name).Scan(&dup)
		if err == nil {
			return ErrFileExists
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		now := time.Now().Unix()
		res, err := tx.ExecContext(ctx, `
INSERT INTO files(folder_id, name, size, mime, blob, sha256, retention_days, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`, f.FolderID, f.Name, f.Size, f.MIME, f.Blob, f.SHA256, f.RetentionDays, now, now)
		if err != nil {
			return fmt.Errorf("store: файл: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		f.ID = id
		f.CreatedAt = time.Unix(now, 0)
		f.UpdatedAt = time.Unix(now, 0)
		return nil
	})
	if err != nil {
		return FileEntry{}, err
	}
	return f, nil
}

// RenameFile переименовывает файл.
func (s *Store) RenameFile(ctx context.Context, id int64, name string) (FileEntry, error) {
	var out FileEntry
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, `
SELECT id, folder_id, name, size, mime, blob, sha256, retention_days, deleted_at, created_at, updated_at FROM files WHERE id = ?`, id)
		f, err := scanFile(row)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var dup int64
		err = tx.QueryRowContext(ctx,
			"SELECT id FROM files WHERE folder_id = ? AND name = ? AND id <> ?", f.FolderID, name, id).Scan(&dup)
		if err == nil {
			return ErrFileExists
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		now := time.Now().Unix()
		if _, err := tx.ExecContext(ctx, "UPDATE files SET name = ?, updated_at = ? WHERE id = ?", name, now, id); err != nil {
			return fmt.Errorf("store: переименование файла: %w", err)
		}
		f.Name = name
		f.UpdatedAt = time.Unix(now, 0)
		out = f
		return nil
	})
	if err != nil {
		return FileEntry{}, err
	}
	return out, nil
}

// DeleteFile удаляет метаданные и возвращает запись (blob чистит сервис).
func (s *Store) DeleteFile(ctx context.Context, id int64) (FileEntry, error) {
	var out FileEntry
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, `
SELECT id, folder_id, name, size, mime, blob, sha256, retention_days, deleted_at, created_at, updated_at FROM files WHERE id = ?`, id)
		f, err := scanFile(row)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM files WHERE id = ?", id); err != nil {
			return fmt.Errorf("store: удаление файла: %w", err)
		}
		out = f
		return nil
	})
	if err != nil {
		return FileEntry{}, err
	}
	return out, nil
}

// FileStorageUsed суммарный размер файлов.
func (s *Store) FileStorageUsed(ctx context.Context) (int64, error) {
	var used int64
	if err := s.reader(ctx).QueryRowContext(ctx, "SELECT COALESCE(SUM(size), 0) FROM files").Scan(&used); err != nil {
		return 0, fmt.Errorf("store: размер файлов: %w", err)
	}
	return used, nil
}

// ListAllFiles отдаёт все файлы облака: нужно для автоудаления по сроку,
// который может быть переопределён у конкретного файла.
func (s *Store) ListAllFiles(ctx context.Context) ([]FileEntry, error) {
	rows, err := s.reader(ctx).QueryContext(ctx, `
SELECT id, folder_id, name, size, mime, blob, sha256, retention_days, deleted_at, created_at, updated_at
FROM files WHERE deleted_at = 0 ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: все файлы: %w", err)
	}
	defer rows.Close()
	out := []FileEntry{}
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// UpdateFile обновляет имя и срок хранения файла. retentionDays уже проверен
// сервисом: -1 значит «как в облаке».
func (s *Store) UpdateFile(ctx context.Context, id int64, name string, retentionDays int) (FileEntry, error) {
	var out FileEntry
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, `
SELECT id, folder_id, name, size, mime, blob, sha256, retention_days, deleted_at, created_at, updated_at FROM files WHERE id = ?`, id)
		f, err := scanFile(row)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var dup int64
		err = tx.QueryRowContext(ctx,
			"SELECT id FROM files WHERE folder_id = ? AND name = ? AND id <> ?", f.FolderID, name, id).Scan(&dup)
		if err == nil {
			return ErrFileExists
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		now := time.Now().Unix()
		if _, err := tx.ExecContext(ctx,
			"UPDATE files SET name = ?, retention_days = ?, updated_at = ? WHERE id = ?", name, retentionDays, now, id); err != nil {
			return fmt.Errorf("store: изменение файла: %w", err)
		}
		f.Name = name
		f.RetentionDays = retentionDays
		f.UpdatedAt = time.Unix(now, 0)
		out = f
		return nil
	})
	if err != nil {
		return FileEntry{}, err
	}
	return out, nil
}

// TrashFile помечает файл удалённым: он уходит в корзину и не виден в папках.
func (s *Store) TrashFile(ctx context.Context, id int64, at time.Time) (FileEntry, error) {
	var out FileEntry
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, `
SELECT id, folder_id, name, size, mime, blob, sha256, retention_days, deleted_at, created_at, updated_at FROM files WHERE id = ?`, id)
		f, err := scanFile(row)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE files SET deleted_at = ?, updated_at = ? WHERE id = ?", at.Unix(), at.Unix(), id); err != nil {
			return fmt.Errorf("store: перенос файла в корзину: %w", err)
		}
		f.DeletedAt = at
		f.UpdatedAt = at
		out = f
		return nil
	})
	if err != nil {
		return FileEntry{}, err
	}
	return out, nil
}

// RestoreFile возвращает файл из корзины в папку с новым именем и свежим
// сроком хранения (created_at = now).
func (s *Store) RestoreFile(ctx context.Context, id, folderID int64, name string, now time.Time) (FileEntry, error) {
	var out FileEntry
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, `
SELECT id, folder_id, name, size, mime, blob, sha256, retention_days, deleted_at, created_at, updated_at FROM files WHERE id = ?`, id)
		f, err := scanFile(row)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE files SET folder_id = ?, name = ?, deleted_at = 0, created_at = ?, updated_at = ? WHERE id = ?`,
			folderID, name, now.Unix(), now.Unix(), id); err != nil {
			return fmt.Errorf("store: восстановление файла: %w", err)
		}
		f.FolderID = folderID
		f.Name = name
		f.DeletedAt = time.Time{}
		f.CreatedAt = now
		f.UpdatedAt = now
		out = f
		return nil
	})
	if err != nil {
		return FileEntry{}, err
	}
	return out, nil
}

// ListTrashFiles отдаёт содержимое корзины: сначала недавно удалённые.
func (s *Store) ListTrashFiles(ctx context.Context) ([]FileEntry, error) {
	rows, err := s.reader(ctx).QueryContext(ctx, `
SELECT id, folder_id, name, size, mime, blob, sha256, retention_days, deleted_at, created_at, updated_at
FROM files WHERE deleted_at > 0 ORDER BY deleted_at DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: корзина файлов: %w", err)
	}
	defer rows.Close()
	out := []FileEntry{}
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// DeleteFileLinks убирает публичные ссылки файла (при переносе в корзину).
func (s *Store) DeleteFileLinks(ctx context.Context, fileID int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM file_links WHERE file_id = ?", fileID); err != nil {
			return fmt.Errorf("store: удаление ссылок файла: %w", err)
		}
		return nil
	})
}

// SetInheritedFileRetention назначает срок файлам, у которых он ещё «как в
// облаке» (−1). Возвращает число обновлённых записей.
func (s *Store) SetInheritedFileRetention(ctx context.Context, days int) (int64, error) {
	var updated int64
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE files SET retention_days = ? WHERE retention_days = -1", days)
		if err != nil {
			return fmt.Errorf("store: назначение срока файлам: %w", err)
		}
		updated, err = res.RowsAffected()
		return err
	})
	if err != nil {
		return 0, err
	}
	return updated, nil
}
