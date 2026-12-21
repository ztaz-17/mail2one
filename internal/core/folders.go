package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"mail2one/internal/contracts"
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
	delimiter := "/"
	if len(folders) > 0 && folders[0].Delimiter != "" {
		delimiter = folders[0].Delimiter
	}
	return s.st.WithTx(ctx, func(tx context.Context) error {
		if _, err := s.st.UpsertFolder(tx, store.Folder{
			AccountID: accountID, Name: name, Delimiter: delimiter, Role: "", UIDValidity: 0,
		}); err != nil {
			return err
		}
		if err := s.enqueueAction(tx, accountID, contracts.ActionJob{
			Kind: contracts.ActionFolderCreate, Folder: name,
		}); err != nil {
			return err
		}
		if err := s.addJournal(tx, journalSystemKind, accountID, "Создана папка "+name, ""); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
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
	return s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.enqueueAction(tx, folder.AccountID, contracts.ActionJob{
			Kind: contracts.ActionFolderRename, Folder: folder.Name, Target: name,
		}); err != nil {
			return err
		}
		if err := s.st.UpdateFolderName(tx, folder.ID, name); err != nil {
			return err
		}
		if err := s.addJournal(tx, journalSystemKind, folder.AccountID,
			"Папка переименована: "+folder.Name+" -> "+name, ""); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
}

// DeleteFolder удаляет папку на сервере. Непустую папку удаляем только
// с явным подтверждением.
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
	return s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.enqueueAction(tx, folder.AccountID, contracts.ActionJob{
			Kind: contracts.ActionFolderDelete, Folder: folder.Name,
		}); err != nil {
			return err
		}
		if err := s.st.DeleteFolderLocal(tx, folder.ID); err != nil {
			return err
		}
		if err := s.addJournal(tx, journalSystemKind, folder.AccountID,
			"Удалена папка "+folder.Name, fmt.Sprintf("писем: %d", folder.Total)); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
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
