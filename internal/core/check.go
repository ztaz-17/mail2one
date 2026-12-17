package core

import (
	"context"

	"mail2one/internal/contracts"
)

// imapChecker умеет проверить вход без открытия долгой сессии. У remote
// dialer проверка идёт через sync-процесс; локальный dialer её не реализует,
// тогда используется Open+Close.
type imapChecker interface {
	Check(ctx context.Context, account contracts.AccountConfig) error
}

func (s *Service) checkIMAP(ctx context.Context, account contracts.AccountConfig) error {
	if checker, ok := s.dialer.(imapChecker); ok {
		return checker.Check(ctx, account)
	}
	session, err := s.dialer.Open(ctx, account)
	if err != nil {
		return err
	}
	return session.Close()
}
