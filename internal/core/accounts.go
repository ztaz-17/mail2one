package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/platform/oauth"
	"mail2one/internal/store"
)

// AccountView описание ящика для интерфейса.
type AccountView struct {
	ID                  int64  `json:"id"`
	Email               string `json:"email"`
	Name                string `json:"name"`
	Color               string `json:"color"`
	Enabled             bool   `json:"enabled"`
	AllowExternalImages bool   `json:"allow_external_images"`
	AuthType            string `json:"auth_type,omitempty"`
	OAuthProvider       string `json:"oauth_provider,omitempty"`
	IMAPHost            string `json:"imap_host"`
	IMAPPort            int    `json:"imap_port"`
	IMAPSecurity        string `json:"imap_security"`
	IMAPUser            string `json:"imap_user"`
	SMTPHost            string `json:"smtp_host"`
	SMTPPort            int    `json:"smtp_port"`
	SMTPSecurity        string `json:"smtp_security"`
	SMTPUser            string `json:"smtp_user"`
}

func accountViewFrom(a store.Account, index int) AccountView {
	color := a.Color
	if !validAccountColor(color) {
		color = accountPalette[index%len(accountPalette)]
	}
	return AccountView{
		ID: a.ID, Email: a.Email, Name: a.Name, Color: color, Enabled: a.Enabled,
		AllowExternalImages: a.AllowExternalImages,
		IMAPHost:            a.IMAPHost, IMAPPort: a.IMAPPort, IMAPSecurity: a.IMAPSecurity, IMAPUser: a.IMAPUser,
		SMTPHost: a.SMTPHost, SMTPPort: a.SMTPPort, SMTPSecurity: a.SMTPSecurity, SMTPUser: a.SMTPUser,
	}
}

// AccountSettingsInput новые настройки уже подключённого ящика. Пустой пароль
// и пустые поля серверов означают «оставить как было».
type AccountSettingsInput struct {
	Email    string
	Name     string
	Color    string
	Password string
	// AllowExternalImages меняет настройку загрузки внешних картинок; nil
	// означает «оставить как было».
	AllowExternalImages *bool
	IMAP                contracts.ServerConfig
	SMTP                contracts.ServerConfig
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

var accountPalette = presetHexes()

func validAccountColor(color string) bool {
	return isHexColor(color)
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
		Email:               in.Email,
		Name:                in.Name,
		Color:               accountPalette[0],
		Enabled:             true,
		AllowExternalImages: true,
		IMAPHost:            in.IMAP.Host,
		IMAPPort:            in.IMAP.Port,
		IMAPSecurity:        in.IMAP.Security,
		IMAPUser:            in.IMAP.User,
		IMAPSecret:          imapSecret,
		SMTPHost:            in.SMTP.Host,
		SMTPPort:            in.SMTP.Port,
		SMTPSecurity:        in.SMTP.Security,
		SMTPUser:            in.SMTP.User,
		SMTPSecret:          smtpSecret,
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
	if in.IMAP.User == "" {
		in.IMAP.User = in.Email
	}
	if in.SMTP.User == "" {
		in.SMTP.User = in.IMAP.User
	}
	if in.SMTP.Secret == "" {
		in.SMTP.Secret = in.IMAP.Secret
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
	if err := s.checkIMAP(ctx, cfg); err != nil {
		return AccountView{}, fmt.Errorf("%w: проверка IMAP: %v", ErrAccountInvalid, err)
	}
	if err := s.checkSMTP(ctx, in.SMTP); err != nil {
		return AccountView{}, fmt.Errorf("%w: проверка SMTP: %v", ErrAccountInvalid, err)
	}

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
		Email: in.Email, Name: in.Name, Color: color, Enabled: true, AllowExternalImages: true,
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
	return AccountView{ID: id, Email: in.Email, Name: in.Name, Color: color, Enabled: true, AllowExternalImages: true}, nil
}

// UpdateAccount меняет название, цвет и включённость ящика.
func (s *Service) UpdateAccount(ctx context.Context, id int64, name, color string, enabled, allowExternalImages *bool) (AccountView, error) {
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
	allowImages := account.AllowExternalImages
	if allowExternalImages != nil {
		allowImages = *allowExternalImages
	}
	if err := s.st.UpdateAccount(ctx, id, strings.TrimSpace(name), color, enabledValue, allowImages); err != nil {
		return AccountView{}, err
	}
	updated := account
	updated.Name = strings.TrimSpace(name)
	updated.Color = color
	updated.Enabled = enabledValue
	updated.AllowExternalImages = allowImages
	return s.accountView(ctx, updated, 0), nil
}

// UpdateAccountSettings меняет настройки подключённого ящика: адрес, имя,
// цвет, IMAP/SMTP, логины и пароль. Пустой пароль оставляет старый. Если
// меняются серверы или пароль, сначала проверяем вход в IMAP.
func (s *Service) UpdateAccountSettings(ctx context.Context, id int64, in AccountSettingsInput) (AccountView, error) {
	old, err := s.st.GetAccount(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return AccountView{}, ErrNotFound
		}
		return AccountView{}, err
	}
	if _, oerr := s.st.GetAccountOAuth(ctx, id); oerr == nil {
		// OAuth-ящик: серверы, логины и пароль задаёт провайдер; здесь можно
		// сменить только имя, цвет и политику картинок.
		name := strings.TrimSpace(in.Name)
		if name == "" {
			name = old.Name
		}
		color := in.Color
		if !validAccountColor(color) {
			color = old.Color
		}
		if color == "" {
			color = accountPalette[0]
		}
		allowImages := old.AllowExternalImages
		if in.AllowExternalImages != nil {
			allowImages = *in.AllowExternalImages
		}
		if err := s.st.UpdateAccount(ctx, id, name, color, old.Enabled, allowImages); err != nil {
			return AccountView{}, err
		}
		updated := old
		updated.Name, updated.Color, updated.AllowExternalImages = name, color, allowImages
		return s.accountView(ctx, updated, 0), nil
	} else if !errors.Is(oerr, store.ErrNotFound) {
		return AccountView{}, oerr
	}
	email := strings.TrimSpace(in.Email)
	if email == "" {
		email = old.Email
	}
	accounts, err := s.st.ListAccounts(ctx)
	if err != nil {
		return AccountView{}, err
	}
	for _, a := range accounts {
		if a.ID != id && strings.EqualFold(a.Email, email) {
			return AccountView{}, ErrAccountExists
		}
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = old.Name
	}
	color := in.Color
	if !validAccountColor(color) {
		color = old.Color
	}
	if color == "" {
		color = accountPalette[0]
	}
	imapHost := strings.TrimSpace(in.IMAP.Host)
	if imapHost == "" {
		imapHost = old.IMAPHost
	}
	imapPort := in.IMAP.Port
	if imapPort <= 0 {
		imapPort = old.IMAPPort
	}
	if imapPort <= 0 {
		imapPort = 993
	}
	imapSecurity := strings.TrimSpace(in.IMAP.Security)
	if imapSecurity == "" {
		imapSecurity = old.IMAPSecurity
	}
	if imapSecurity == "" {
		imapSecurity = "ssl"
	}
	imapUser := strings.TrimSpace(in.IMAP.User)
	if imapUser == "" {
		if old.IMAPUser == "" || old.IMAPUser == old.Email {
			imapUser = email
		} else {
			imapUser = old.IMAPUser
		}
	}
	smtpHost := strings.TrimSpace(in.SMTP.Host)
	if smtpHost == "" {
		smtpHost = old.SMTPHost
	}
	smtpPort := in.SMTP.Port
	if smtpPort <= 0 {
		smtpPort = old.SMTPPort
	}
	if smtpPort <= 0 {
		smtpPort = 465
	}
	smtpSecurity := strings.TrimSpace(in.SMTP.Security)
	if smtpSecurity == "" {
		smtpSecurity = old.SMTPSecurity
	}
	if smtpSecurity == "" {
		smtpSecurity = "ssl"
	}
	smtpUser := strings.TrimSpace(in.SMTP.User)
	if smtpUser == "" {
		if old.SMTPUser == "" || old.SMTPUser == old.Email {
			smtpUser = email
		} else {
			smtpUser = old.SMTPUser
		}
	}
	if imapHost == "" || smtpHost == "" {
		return AccountView{}, fmt.Errorf("%w: нужны адреса серверов", ErrAccountInvalid)
	}
	for _, security := range []string{imapSecurity, smtpSecurity} {
		if security != "ssl" && security != "starttls" {
			return AccountView{}, fmt.Errorf("%w: неизвестная защита соединения", ErrAccountInvalid)
		}
	}
	box, err := s.Box()
	if err != nil {
		return AccountView{}, err
	}
	password := in.Password
	if password == "" {
		password = in.IMAP.Secret
	}
	var imapSecret, smtpSecret string
	if password != "" {
		imapSecret, smtpSecret = password, password
	} else {
		imapSecret, err = box.Decrypt(old.IMAPSecret)
		if err != nil {
			return AccountView{}, fmt.Errorf("core: секрет IMAP %s: %w", old.Email, err)
		}
		smtpSecret, err = box.Decrypt(old.SMTPSecret)
		if err != nil {
			return AccountView{}, fmt.Errorf("core: секрет SMTP %s: %w", old.Email, err)
		}
	}
	if in.SMTP.Secret != "" {
		smtpSecret = in.SMTP.Secret
	}
	if imapSecret == "" {
		return AccountView{}, fmt.Errorf("%w: нужен пароль", ErrAccountInvalid)
	}
	imapChanged := email != old.Email || imapHost != old.IMAPHost || imapPort != old.IMAPPort ||
		imapSecurity != old.IMAPSecurity || imapUser != old.IMAPUser || password != ""
	smtpChanged := email != old.Email || smtpHost != old.SMTPHost || smtpPort != old.SMTPPort ||
		smtpSecurity != old.SMTPSecurity || smtpUser != old.SMTPUser || password != "" || in.SMTP.Secret != ""
	cfg := contracts.AccountConfig{
		Email: email, Name: name,
		IMAP: contracts.ServerConfig{Host: imapHost, Port: imapPort, Security: imapSecurity, User: imapUser, Secret: imapSecret},
		SMTP: contracts.ServerConfig{Host: smtpHost, Port: smtpPort, Security: smtpSecurity, User: smtpUser, Secret: smtpSecret},
	}
	if imapChanged || smtpChanged {
		if err := s.checkIMAP(ctx, cfg); err != nil {
			return AccountView{}, fmt.Errorf("%w: проверка IMAP: %v", ErrAccountInvalid, err)
		}
	}
	if smtpChanged {
		if err := s.checkSMTP(ctx, cfg.SMTP); err != nil {
			return AccountView{}, fmt.Errorf("%w: проверка SMTP: %v", ErrAccountInvalid, err)
		}
	}
	encIMAP, err := box.Encrypt(imapSecret)
	if err != nil {
		return AccountView{}, err
	}
	encSMTP, err := box.Encrypt(smtpSecret)
	if err != nil {
		return AccountView{}, err
	}
	allowImages := old.AllowExternalImages
	if in.AllowExternalImages != nil {
		allowImages = *in.AllowExternalImages
	}
	updated := store.Account{
		ID: id, Email: email, Name: name, Color: color, Enabled: old.Enabled, AllowExternalImages: allowImages,
		IMAPHost: imapHost, IMAPPort: imapPort, IMAPSecurity: imapSecurity, IMAPUser: imapUser, IMAPSecret: encIMAP,
		SMTPHost: smtpHost, SMTPPort: smtpPort, SMTPSecurity: smtpSecurity, SMTPUser: smtpUser, SMTPSecret: encSMTP,
	}
	if err := s.st.UpdateAccountSettings(ctx, updated); err != nil {
		return AccountView{}, err
	}
	_ = s.addJournal(ctx, journalSystemKind, id, "Изменены настройки ящика "+email, "")
	if imapChanged || smtpChanged {
		s.TriggerSync()
	}
	return s.accountView(ctx, updated, 0), nil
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
	if err := s.checkIMAP(ctx, cfg); err != nil {
		return fmt.Errorf("%w: проверка IMAP: %v", ErrAccountInvalid, err)
	}
	if err := s.checkSMTP(ctx, cfg.SMTP); err != nil {
		return fmt.Errorf("%w: проверка SMTP: %v", ErrAccountInvalid, err)
	}
	return nil
}

// checkSMTP проверяет вход в SMTP, если отправитель умеет проверять
// соединение. В тестах и при отключённом отправителе проверка пропускается.
func (s *Service) checkSMTP(ctx context.Context, server contracts.ServerConfig) error {
	checker, ok := s.sender.(smtpChecker)
	if !ok {
		return nil
	}
	return checker.Check(ctx, server)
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
	if s.remoteSync() {
		go s.requestRemoteSync(id, "")
		return nil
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
		if errors.Is(err, errSyncDeferred) {
			s.log.Info("синхронизация папки отложена: есть очередь действий", "account", account.Email, "folder", folder)
			return nil
		}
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
	if s.remoteSync() {
		go s.requestRemoteSync(accountID, folder)
		return
	}
	s.bgWG.Add(1)
	go func() {
		defer s.bgWG.Done()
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
		out = append(out, s.accountView(ctx, a, index))
	}
	return out, nil
}

// accountView дополняет описание ящика признаком OAuth.
func (s *Service) accountView(ctx context.Context, a store.Account, index int) AccountView {
	view := accountViewFrom(a, index)
	if row, err := s.st.GetAccountOAuth(ctx, a.ID); err == nil {
		view.AuthType = "oauth2"
		view.OAuthProvider = row.Provider
		view.IMAPHost, view.IMAPPort, view.IMAPSecurity = a.IMAPHost, a.IMAPPort, a.IMAPSecurity
		view.SMTPHost, view.SMTPPort, view.SMTPSecurity = a.SMTPHost, a.SMTPPort, a.SMTPSecurity
	}
	return view
}

// accountConfig расшифровывает секреты одного ящика. Для OAuth-ящика
// возвращает свежий access token и серверы провайдера; пароли не читаются.
func (s *Service) accountConfig(ctx context.Context, a store.Account) (contracts.AccountConfig, error) {
	box, err := s.Box()
	if err != nil {
		return contracts.AccountConfig{}, err
	}
	if row, oerr := s.st.GetAccountOAuth(ctx, a.ID); oerr == nil {
		providers, err := oauth.Load(s.cfg.DataDir)
		if err != nil {
			return contracts.AccountConfig{}, err
		}
		provider, ok := oauth.Find(providers, row.Provider)
		if !ok {
			return contracts.AccountConfig{}, fmt.Errorf("core: OAuth-провайдер %q не настроен", row.Provider)
		}
		access, err := s.oauthAccessToken(ctx, box, a, row, provider)
		if err != nil {
			return contracts.AccountConfig{}, err
		}
		return contracts.AccountConfig{
			ID: a.ID, Email: a.Email, Name: a.Name,
			IMAP: contracts.ServerConfig{
				Host: provider.IMAPHost, Port: provider.IMAPPort, Security: provider.IMAPSecurity,
				User: a.Email, Secret: access, Auth: "xoauth2",
			},
			SMTP: contracts.ServerConfig{
				Host: provider.SMTPHost, Port: provider.SMTPPort, Security: provider.SMTPSecurity,
				User: a.Email, Secret: access, Auth: "xoauth2",
			},
		}, nil
	} else if !errors.Is(oerr, store.ErrNotFound) {
		return contracts.AccountConfig{}, oerr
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
