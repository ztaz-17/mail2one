package core

import (
	"context"
	"os"
)

// SettingsView настройки и состояние хаба для интерфейса.
type SettingsView struct {
	HasPassword bool   `json:"has_password"`
	Locked      bool   `json:"locked"`
	SyncEvery   string `json:"sync_every"`
	BackupDir   string `json:"backup_dir"`
	BackupKeep  int    `json:"backup_keep"`
	BasePath    string `json:"base_path"`
	DBSize      int64  `json:"db_size"`
}

// Settings отдаёт состояние хаба.
func (s *Service) Settings(ctx context.Context) (SettingsView, error) {
	has, err := s.HasPassword(ctx)
	if err != nil {
		return SettingsView{}, err
	}
	view := SettingsView{
		HasPassword: has,
		Locked:      s.Locked(),
		SyncEvery:   s.cfg.SyncEvery.String(),
		BackupDir:   s.cfg.BackupDirOr(),
		BackupKeep:  s.cfg.BackupKeep,
		BasePath:    s.cfg.BasePath,
	}
	if info, err := os.Stat(s.cfg.DBPath()); err == nil {
		view.DBSize = info.Size()
	}
	return view, nil
}

// FolderCounts суммарное число писем и непрочитанных по всем папкам.
func (s *Service) FolderCounts(ctx context.Context) (total, unread int, err error) {
	folders, err := s.Folders(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, f := range folders {
		total += f.Total
		unread += f.Unread
	}
	return total, unread, nil
}
