package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/store"
)

// AccountView описание ящика для интерфейса.
type AccountView struct {
	ID      int64  `json:"id"`
	Email   string `json:"email"`
	Name    string `json:"name"`
	Color   string `json:"color"`
	Enabled bool   `json:"enabled"`
}

// AccountInput данные для заведения ящика.
type AccountInput struct {
	Email   string
	Name    string
	Color   string
	Enabled bool
	IMAP    contracts.ServerConfig
	SMTP    contracts.ServerConfig
}

var accountPalette = []string{
	"#1a73e8", "#188038", "#d93025", "#a142f4", "#e8710a", "#0d9488",
}

func validAccountColor(color string) bool {
	if len(color) != 7 || color[0] != '#' {
		return false
	}
	for _, char := range color[1:] {
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f') || (char >= 'A' && char <= 'F')) {
			return false
		}
	}
	return true
}

// SetupAccount заводит первый ящик. Вызывается только в режиме setup,
// когда пароль ещё не задан или уже введён.
func (s *Service) SetupAccount(ctx context.Context, masterPassword string, in AccountInput) (int64, error) {
	has, err := s.HasPassword(ctx)
	if err != nil {
		return 0, err
	}
	if !has {
		if err := s.SetInitialPassword(ctx, masterPassword); err != nil {
			return 0, err
		}
	} else if s.Locked() {
		return 0, ErrLocked
	}
	if in.Email == "" || in.IMAP.Host == "" || in.SMTP.Host == "" {
		return 0, fmt.Errorf("core: у ящика должны быть адрес и серверы")
	}
	box, err := s.Box()
	if err != nil {
		return 0, err
	}
	imapSecret, err := box.Encrypt(in.IMAP.Secret)
	if err != nil {
		return 0, err
	}
	smtpSecret, err := box.Encrypt(in.SMTP.Secret)
	if err != nil {
		return 0, err
	}
	id, err := s.st.InsertAccount(ctx, store.Account{
		Email:        in.Email,
		Name:         in.Name,
		Color:        accountPalette[0],
		Enabled:      true,
		IMAPHost:     in.IMAP.Host,
		IMAPPort:     in.IMAP.Port,
		IMAPSecurity: in.IMAP.Security,
		IMAPUser:     in.IMAP.User,
		IMAPSecret:   imapSecret,
		SMTPHost:     in.SMTP.Host,
		SMTPPort:     in.SMTP.Port,
		SMTPSecurity: in.SMTP.Security,
		SMTPUser:     in.SMTP.User,
		SMTPSecret:   smtpSecret,
	})
	if err != nil {
		return 0, err
	}
	_ = s.addJournal(ctx, journalSystemKind, id, "Заведён ящик "+in.Email, "")
	return id, nil
}

// Ошибки подключения ящиков.
var (
	ErrAccountExists  = errors.New("core: ящик уже подключён")
	ErrAccountInvalid = errors.New("core: неверные настройки ящика")
)

// AddAccount проверяет соединение и заводит ещё один ящик.
func (s *Service) AddAccount(ctx context.Context, in AccountInput) (AccountView, error) {
	if box, err := s.Box(); err != nil || box == nil {
		if err != nil {
			return AccountView{}, err
		}
	}
	in.Email = strings.TrimSpace(in.Email)
	in.IMAP.User = strings.TrimSpace(in.IMAP.User)
	in.SMTP.User = strings.TrimSpace(in.SMTP.User)
	if in.Email == "" || in.IMAP.Host == "" || in.SMTP.Host == "" || in.IMAP.Secret == "" {
		return AccountView{}, fmt.Errorf("%w: нужны адрес, серверы и пароль", ErrAccountInvalid)
	}
	accounts, err := s.st.ListAccounts(ctx)
	if err != nil {
		return AccountView{}, err
	}
	for _, account := range accounts {
		if strings.EqualFold(account.Email, in.Email) {
			return AccountView{}, ErrAccountExists
		}
	}
	cfg := contracts.AccountConfig{
		Email: in.Email, Name: in.Name, IMAP: in.IMAP, SMTP: in.SMTP,
	}
	session, err := s.dialer.Open(ctx, cfg)
	if err != nil {
		return AccountView{}, fmt.Errorf("%w: проверка IMAP: %v", ErrAccountInvalid, err)
	}
	_ = session.Close()

	color := in.Color
	if !validAccountColor(color) {
		color = accountPalette[len(accounts)%len(accountPalette)]
	}
	box, err := s.Box()
	if err != nil {
		return AccountView{}, err
	}
	imapSecret, err := box.Encrypt(in.IMAP.Secret)
	if err != nil {
		return AccountView{}, err
	}
	smtpSecret, err := box.Encrypt(in.SMTP.Secret)
	if err != nil {
		return AccountView{}, err
	}
	id, err := s.st.InsertAccount(ctx, store.Account{
		Email: in.Email, Name: in.Name, Color: color, Enabled: true,
		IMAPHost: in.IMAP.Host, IMAPPort: in.IMAP.Port, IMAPSecurity: in.IMAP.Security,
		IMAPUser: in.IMAP.User, IMAPSecret: imapSecret,
		SMTPHost: in.SMTP.Host, SMTPPort: in.SMTP.Port, SMTPSecurity: in.SMTP.Security,
		SMTPUser: in.SMTP.User, SMTPSecret: smtpSecret,
	})
	if err != nil {
		return AccountView{}, err
	}
	_ = s.addJournal(ctx, journalSystemKind, id, "Подключён ящик "+in.Email, "")
	s.TriggerSync()
	return AccountView{ID: id, Email: in.Email, Name: in.Name, Color: color, Enabled: true}, nil
}

// UpdateAccount меняет название, цвет и включённость ящика.
func (s *Service) UpdateAccount(ctx context.Context, id int64, name, color string, enabled *bool) (AccountView, error) {
	account, err := s.st.GetAccount(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return AccountView{}, ErrNotFound
		}
		return AccountView{}, err
	}
	if strings.TrimSpace(name) == "" {
		name = account.Name
	}
	if !validAccountColor(color) {
		color = account.Color
	}
	if color == "" {
		color = accountPalette[0]
	}
	enabledValue := account.Enabled
	if enabled != nil {
		enabledValue = *enabled
	}
	if err := s.st.UpdateAccount(ctx, id, strings.TrimSpace(name), color, enabledValue); err != nil {
		return AccountView{}, err
	}
	return AccountView{ID: id, Email: account.Email, Name: strings.TrimSpace(name), Color: color, Enabled: enabledValue}, nil
}

// TestAccount проверяет вход в ящик по сохранённым данным.
func (s *Service) TestAccount(ctx context.Context, id int64) error {
	account, err := s.st.GetAccount(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	cfg, err := s.accountConfig(ctx, account)
	if err != nil {
		return err
	}
	session, err := s.dialer.Open(ctx, cfg)
	if err != nil {
		return fmt.Errorf("%w: проверка IMAP: %v", ErrAccountInvalid, err)
	}
	_ = session.Close()
	return nil
}

// SyncAccountNow запускает синхронизацию, если ящик включён.
func (s *Service) SyncAccountNow(ctx context.Context, id int64) error {
	account, err := s.st.GetAccount(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	if !account.Enabled {
		return fmt.Errorf("%w: ящик выключен", ErrAccountInvalid)
	}
	s.syncMu.Lock()
	running := s.syncState.Running
	s.syncMu.Unlock()
	if running {
		return ErrSyncRunning
	}
	s.runSyncAccounts(ctx, []store.Account{account})
	return nil
}

// SyncFolderNow синхронизирует одну папку ящика. Используется IDLE: пришло
// письмо в INBOX — не нужно заново обходить все папки ящика.
func (s *Service) SyncFolderNow(ctx context.Context, accountID int64, folder string) error {
	account, err := s.st.GetAccount(ctx, accountID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	if !account.Enabled {
		return fmt.Errorf("%w: ящик выключен", ErrAccountInvalid)
	}
	if strings.TrimSpace(folder) == "" {
		return fmt.Errorf("%w: не указана папка", ErrAccountInvalid)
	}
	s.syncMu.Lock()
	running := s.syncState.Running
	s.syncMu.Unlock()
	if running {
		return ErrSyncRunning
	}
	s.syncMu.Lock()
	if s.syncState.Running {
		s.syncMu.Unlock()
		return ErrSyncRunning
	}
	s.syncState.Running = true
	s.syncState.LastError = ""
	s.syncState.Progress = account.Email + ": " + folder
	s.syncMu.Unlock()
	defer func() {
		s.syncMu.Lock()
		s.syncState.Running = false
		s.syncState.LastAt = time.Now()
		s.syncMu.Unlock()
	}()
	if err := s.syncAccountFolders(ctx, account, folder); err != nil {
		s.setSyncState(func(st *SyncStatus) { st.LastError = account.Email + ": " + err.Error() })
		s.log.Error("синхронизация папки", "account", account.Email, "folder", folder, "error", err)
		_ = s.addJournal(ctx, journalSyncKind, account.ID, "Ошибка синхронизации папки "+folder, err.Error())
		return err
	}
	s.log.Info("синхронизация папки по IDLE", "account", account.Email, "folder", folder)
	s.finishSync(ctx)
	return nil
}

// TriggerFolderSync запускает синхронизацию одной папки в фоне. Если сейчас
// идёт полный проход, ждёт его окончания и повторяет.
func (s *Service) TriggerFolderSync(accountID int64, folder string) {
	go func() {
		for attempt := 0; attempt < 60; attempt++ {
			err := s.SyncFolderNow(context.Background(), accountID, folder)
			if err == nil || !errors.Is(err, ErrSyncRunning) {
				return
			}
			time.Sleep(2 * time.Second)
		}
	}()
}

// DeleteAccount убирает ящик из хаба. В самом почтовом ящике ничего не меняется.
func (s *Service) DeleteAccount(ctx context.Context, id int64) error {
	account, err := s.st.GetAccount(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	if err := s.st.DeleteAccount(ctx, id); err != nil {
		return err
	}
	_ = s.addJournal(ctx, journalSystemKind, 0, "Отключён ящик "+account.Email, "")
	return nil
}

// Accounts отдаёт все ящики для интерфейса.
func (s *Service) Accounts(ctx context.Context) ([]AccountView, error) {
	list, err := s.st.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AccountView, 0, len(list))
	for index, a := range list {
		color := a.Color
		if !validAccountColor(color) {
			color = accountPalette[index%len(accountPalette)]
		}
		out = append(out, AccountView{ID: a.ID, Email: a.Email, Name: a.Name, Color: color, Enabled: a.Enabled})
	}
	return out, nil
}

// accountConfig расшифровывает секреты одного ящика.
func (s *Service) accountConfig(ctx context.Context, a store.Account) (contracts.AccountConfig, error) {
	box, err := s.Box()
	if err != nil {
		return contracts.AccountConfig{}, err
	}
	imapSecret, err := box.Decrypt(a.IMAPSecret)
	if err != nil {
		return contracts.AccountConfig{}, fmt.Errorf("core: секрет IMAP %s: %w", a.Email, err)
	}
	smtpSecret, err := box.Decrypt(a.SMTPSecret)
	if err != nil {
		return contracts.AccountConfig{}, fmt.Errorf("core: секрет SMTP %s: %w", a.Email, err)
	}
	return contracts.AccountConfig{
		ID:    a.ID,
		Email: a.Email,
		Name:  a.Name,
		IMAP: contracts.ServerConfig{
			Host: a.IMAPHost, Port: a.IMAPPort, Security: a.IMAPSecurity,
			User: a.IMAPUser, Secret: imapSecret,
		},
		SMTP: contracts.ServerConfig{
			Host: a.SMTPHost, Port: a.SMTPPort, Security: a.SMTPSecurity,
			User: a.SMTPUser, Secret: smtpSecret,
		},
	}, nil
}

// AccountConfig отдаёт ящик с расшифрованными секретами.
func (s *Service) AccountConfig(ctx context.Context, id int64) (contracts.AccountConfig, error) {
	a, err := s.st.GetAccount(ctx, id)
	if err != nil {
		return contracts.AccountConfig{}, err
	}
	return s.accountConfig(ctx, a)
}
