package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Backup делает снимок базы через VACUUM INTO и чистит старые копии.
func (s *Service) Backup(ctx context.Context) (string, error) {
	dir := s.cfg.BackupDirOr()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("core: каталог бэкапа: %w", err)
	}
	name := "mail2one-" + time.Now().Format("20060102-150405") + ".db"
	path := filepath.Join(dir, name)
	if err := s.st.BackupTo(ctx, path); err != nil {
		return "", err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		s.log.Warn("права на бэкап", "path", path, "error", err)
	}
	if err := pruneBackups(dir, s.cfg.BackupKeep); err != nil {
		s.log.Warn("чистка бэкапов", "error", err)
	}
	_ = s.addJournal(ctx, journalSystemKind, 0, "Бэкап базы", filepath.Base(path))
	return path, nil
}

// pruneBackups оставляет последние keep файлов вида mail2one-*.db.
func pruneBackups(dir string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, "mail2one-") && strings.HasSuffix(name, ".db") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) <= keep {
		return nil
	}
	for _, name := range names[:len(names)-keep] {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}
