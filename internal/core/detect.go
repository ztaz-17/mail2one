package core

import (
	"context"
	"errors"
	"fmt"
	netmail "net/mail"
	"strings"

	"mail2one/internal/contracts"
	"mail2one/internal/platform/detect"
)

// DetectedServer найденные параметры сервера.
type DetectedServer = contracts.DetectedServer

// DetectedAccount параметры, подобранные мастером подключения.
type DetectedAccount = contracts.DetectedAccount

// ErrDetectFailed не удалось определить серверы по домену.
var ErrDetectFailed = errors.New("core: не удалось определить серверы")

// DetectAccount подбирает IMAP и SMTP по домену адреса. В режиме core
// сетевые проверки выполняет sync-процесс; в all - локальный пакет detect.
func (s *Service) DetectAccount(ctx context.Context, email string) (DetectedAccount, error) {
	parsed, err := netmail.ParseAddress(strings.TrimSpace(email))
	if err != nil || parsed.Address == "" {
		return DetectedAccount{}, fmt.Errorf("%w: неверный адрес", ErrAccountInvalid)
	}
	at := strings.LastIndexByte(parsed.Address, '@')
	if at < 0 || at == len(parsed.Address)-1 {
		return DetectedAccount{}, fmt.Errorf("%w: неверный адрес", ErrAccountInvalid)
	}
	if s.remoteSync() {
		resp, err := s.syncMailOp(ctx, contracts.MailOpRequest{Op: contracts.MailOpDetect, Email: parsed.Address})
		if err != nil {
			return DetectedAccount{}, fmt.Errorf("%w: %v", ErrDetectFailed, err)
		}
		if resp.Detected == nil {
			return DetectedAccount{}, fmt.Errorf("%w: пустой ответ sync", ErrDetectFailed)
		}
		return *resp.Detected, nil
	}
	result, err := detect.DetectAccount(ctx, parsed.Address)
	if err != nil {
		if errors.Is(err, detect.ErrInvalid) {
			return DetectedAccount{}, fmt.Errorf("%w: неверный адрес", ErrAccountInvalid)
		}
		return DetectedAccount{}, fmt.Errorf("%w: %v", ErrDetectFailed, err)
	}
	return result, nil
}
