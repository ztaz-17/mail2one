package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"mail2one/internal/store"
)

// Ошибки работы с папками.
var (
	ErrFolderExists   = errors.New("core: папка уже есть")
	ErrInvalidFolder  = errors.New("core: неверное имя папки")
	ErrFolderNotEmpty = errors.New("core: папка не пустая")
)

var folderRoles = map[string]bool{
	"": true, "inbox": true, "sent": true, "drafts": true,
	"archive": true, "junk": true, "trash": true,
}

// SetFolderRole назначает папке роль вручную.
func (s *Service) SetFolderRole(ctx context.Context, folderID int64, role string) error {
	if !folderRoles[role] {
		return fmt.Errorf("%w: неизвестная роль %q", ErrInvalidFolder, role)
	}
	folder, err := s.st.GetFolder(ctx, folderID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	if err := s.st.SetFolderRole(ctx, folderID, role); err != nil {
		return err
	}
	_ = s.addJournal(ctx, journalSystemKind, folder.AccountID,
		"Роль папки "+folder.Name+": "+role, "")
	return nil
}

// CreateFolder создаёт папку на сервере и запускает синхронизацию.
func (s *Service) CreateFolder(ctx context.Context, accountID int64, name string) error {
	name, err := validateFolderName(name)
	if err != nil {
		return err
	}
	account, err := s.st.GetAccount(ctx, accountID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	if !account.Enabled {
		return fmt.Errorf("%w: ящик выключен", ErrInvalidFolder)
	}
	folders, err := s.st.ListFolders(ctx, accountID)
	if err != nil {
		return err
	}
	for _, folder := range folders {
		if strings.EqualFold(folder.Name, name) {
			return ErrFolderExists
		}
	}
	session, err := s.openAccountSession(ctx, accountID)
	if err != nil {
		return err
	}
	defer session.Close()
	if err := session.CreateFolder(ctx, name); err != nil {
		return err
	}
	_ = s.addJournal(ctx, journalSystemKind, accountID, "Создана папка "+name, "")
	s.TriggerSync()
	return nil
}

// RenameFolder переименовывает несистемную папку на сервере.
func (s *Service) RenameFolder(ctx context.Context, folderID int64, name string) error {
	folder, err := s.st.GetFolder(ctx, folderID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	if folder.Role != "" {
		return fmt.Errorf("%w: системную папку переименовать нельзя", ErrInvalidFolder)
	}
	name, err = validateFolderName(name)
	if err != nil {
		return err
	}
	if name == folder.Name {
		return nil
	}
	account, err := s.st.GetAccount(ctx, folder.AccountID)
	if err != nil {
		return err
	}
	if !account.Enabled {
		return fmt.Errorf("%w: ящик выключен", ErrInvalidFolder)
	}
	folders, err := s.st.ListFolders(ctx, folder.AccountID)
	if err != nil {
		return err
	}
	for _, item := range folders {
		if item.ID != folder.ID && strings.EqualFold(item.Name, name) {
			return ErrFolderExists
		}
	}
	session, err := s.openAccountSession(ctx, folder.AccountID)
	if err != nil {
		return err
	}
	defer session.Close()
	if err := session.RenameFolder(ctx, folder.Name, name); err != nil {
		return err
	}
	if err := s.st.UpdateFolderName(ctx, folder.ID, name); err != nil {
		s.log.Warn("локальное переименование папки", "error", err)
	}
	_ = s.addJournal(ctx, journalSystemKind, folder.AccountID,
		"Папка переименована: "+folder.Name+" -> "+name, "")
	s.TriggerSync()
	return nil
}

// DeleteFolder удаляет папку на сервере. Непустую папку удаляем только
// с явным подтверждением и после бэкапа базы.
func (s *Service) DeleteFolder(ctx context.Context, folderID int64, allowNonEmpty bool) error {
	folder, err := s.st.GetFolder(ctx, folderID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	if folder.Role != "" {
		return fmt.Errorf("%w: системную папку удалить нельзя", ErrInvalidFolder)
	}
	if folder.Total > 0 && !allowNonEmpty {
		return ErrFolderNotEmpty
	}
	account, err := s.st.GetAccount(ctx, folder.AccountID)
	if err != nil {
		return err
	}
	if !account.Enabled {
		return fmt.Errorf("%w: ящик выключен", ErrInvalidFolder)
	}
	session, err := s.openAccountSession(ctx, folder.AccountID)
	if err != nil {
		return err
	}
	defer session.Close()
	if err := session.DeleteFolder(ctx, folder.Name); err != nil {
		return err
	}
	if err := s.st.DeleteFolderLocal(ctx, folder.ID); err != nil {
		s.log.Warn("локальное удаление папки", "error", err)
	}
	_ = s.addJournal(ctx, journalSystemKind, folder.AccountID,
		"Удалена папка "+folder.Name, fmt.Sprintf("писем: %d", folder.Total))
	s.TriggerSync()
	return nil
}

func validateFolderName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 120 {
		return "", fmt.Errorf("%w: нужно имя до 120 символов", ErrInvalidFolder)
	}
	if name == "." || name == ".." || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return "", fmt.Errorf("%w: нельзя использовать / и \\", ErrInvalidFolder)
	}
	for _, char := range name {
		if unicode.IsControl(char) {
			return "", fmt.Errorf("%w: управляющие символы", ErrInvalidFolder)
		}
	}
	return name, nil
}
