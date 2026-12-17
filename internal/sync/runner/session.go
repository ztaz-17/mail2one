package runner

import (
	"context"

	"mail2one/internal/contracts"
	"mail2one/internal/sync/imap"
)

// syncSession узкий интерфейс IMAP для проходов и IDLE. Sync-процесс не
// импортирует core/store; всё состояние получает через RPC.
type syncSession interface {
	ListFolders(ctx context.Context) ([]contracts.FolderInfo, error)
	FetchEnvelopes(ctx context.Context, folder string) (contracts.FolderInfo, []contracts.Envelope, error)
	FetchNewEnvelopes(ctx context.Context, folder string, sinceUID uint32) (contracts.FolderInfo, []contracts.Envelope, error)
	FetchRaw(ctx context.Context, folder string, uids []uint32) ([]contracts.RawMessage, error)
	Watch(ctx context.Context, folder string) error
	Close() error
}

type openSyncFunc func(ctx context.Context, cfg contracts.AccountConfig) (syncSession, error)

func openIMAP(ctx context.Context, cfg contracts.AccountConfig) (syncSession, error) {
	return imap.Open(ctx, cfg)
}

func openMailIMAP(ctx context.Context, cfg contracts.AccountConfig) (mailOpsSession, error) {
	return imap.Open(ctx, cfg)
}
