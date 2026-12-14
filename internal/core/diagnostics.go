package core

import (
	"context"
	"strings"
	"time"

	"mail2one/internal/contracts"
)

// ProtocolStatus результат проверки одного протокола.
type ProtocolStatus struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	MS    int64  `json:"ms"`
}

// AccountCheck результаты проверки ящика.
type AccountCheck struct {
	IMAP ProtocolStatus `json:"imap"`
	SMTP ProtocolStatus `json:"smtp"`
}

// DiagnosisAccount краткое состояние ящика для диагностики.
type DiagnosisAccount struct {
	ID          int64     `json:"id"`
	Email       string    `json:"email"`
	Enabled     bool      `json:"enabled"`
	IMAPHost    string    `json:"imap_host"`
	SMTPHost    string    `json:"smtp_host"`
	LastSyncAt  time.Time `json:"last_sync_at"`
	LastError   string    `json:"last_error"`
	LastErrorAt time.Time `json:"last_error_at"`
}

// DiagnosticsView сводка для раздела «Диагностика».
type DiagnosticsView struct {
	ServerTime time.Time          `json:"server_time"`
	Sync       SyncStatus         `json:"sync"`
	Accounts   []DiagnosisAccount `json:"accounts"`
	ErrorCount int                `json:"error_count"`
}

// Diagnostics собирает сводку состояния без сетевых проверок.
func (s *Service) Diagnostics(ctx context.Context) (DiagnosticsView, error) {
	accounts, err := s.st.ListAccounts(ctx)
	if err != nil {
		return DiagnosticsView{}, err
	}
	entries, err := s.st.ListJournal(ctx, journalSyncKind, 500)
	if err != nil {
		return DiagnosticsView{}, err
	}
	allEntries, err := s.st.ListJournal(ctx, "", 500)
	if err != nil {
		return DiagnosticsView{}, err
	}
	view := DiagnosticsView{
		ServerTime: time.Now(),
		Sync:       s.SyncStatus(),
		Accounts:   make([]DiagnosisAccount, 0, len(accounts)),
	}
	lastSync := make(map[int64]time.Time)
	lastErr := make(map[int64]storeJournalEntry)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Message, "Синхронизация завершена") {
			if entry.At.After(lastSync[entry.AccountID]) {
				lastSync[entry.AccountID] = entry.At
			}
		}
	}
	for _, entry := range allEntries {
		if entry.AccountID == 0 {
			continue
		}
		if strings.Contains(entry.Message, "Ошибка") || strings.Contains(entry.Message, "ошибка") {
			if entry.At.After(lastErr[entry.AccountID].At) {
				lastErr[entry.AccountID] = storeJournalEntry{At: entry.At, Message: entry.Message, Detail: entry.Detail}
			}
		}
	}
	for _, account := range accounts {
		item := DiagnosisAccount{
			ID: account.ID, Email: account.Email, Enabled: account.Enabled,
			IMAPHost: account.IMAPHost, SMTPHost: account.SMTPHost,
			LastSyncAt: lastSync[account.ID],
		}
		if e, ok := lastErr[account.ID]; ok {
			item.LastError = e.Message
			if e.Detail != "" {
				item.LastError += ": " + e.Detail
			}
			item.LastErrorAt = e.At
			view.ErrorCount++
		}
		view.Accounts = append(view.Accounts, item)
	}
	return view, nil
}

type storeJournalEntry struct {
	At      time.Time
	Message string
	Detail  string
}

// smtpChecker проверяет SMTP-соединение; реализуется почтовым отправителем.
type smtpChecker interface {
	Check(ctx context.Context, server contracts.ServerConfig) error
}

// CheckAccount проверяет IMAP и SMTP ящика без отправки писем.
func (s *Service) CheckAccount(ctx context.Context, id int64) (AccountCheck, error) {
	account, err := s.st.GetAccount(ctx, id)
	if err != nil {
		return AccountCheck{}, err
	}
	cfg, err := s.accountConfig(ctx, account)
	if err != nil {
		return AccountCheck{}, err
	}
	result := AccountCheck{}
	started := time.Now()
	if session, oerr := s.dialer.Open(ctx, cfg); oerr != nil {
		result.IMAP = ProtocolStatus{OK: false, Error: oerr.Error(), MS: time.Since(started).Milliseconds()}
	} else {
		_ = session.Close()
		result.IMAP = ProtocolStatus{OK: true, MS: time.Since(started).Milliseconds()}
	}
	started = time.Now()
	if checker, ok := s.sender.(smtpChecker); ok {
		if serr := checker.Check(ctx, cfg.SMTP); serr != nil {
			result.SMTP = ProtocolStatus{OK: false, Error: serr.Error(), MS: time.Since(started).Milliseconds()}
		} else {
			result.SMTP = ProtocolStatus{OK: true, MS: time.Since(started).Milliseconds()}
		}
	} else {
		result.SMTP = ProtocolStatus{OK: false, Error: "проверка SMTP недоступна", MS: 0}
	}
	return result, nil
}
