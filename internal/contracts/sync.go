package contracts

import "time"

// SyncPlan то, что core отдаёт sync-процессу: ящики с расшифрованными
// настройками и локальное состояние папок. Секреты идут только по loopback.
type SyncPlan struct {
	Accounts       []SyncPlanAccount `json:"accounts"`
	PendingActions int               `json:"pending_actions"`
}

// SyncPlanAccount ящик и его папки.
type SyncPlanAccount struct {
	ID      int64            `json:"id"`
	Email   string           `json:"email"`
	Config  AccountConfig    `json:"config"`
	Folders []SyncPlanFolder `json:"folders"`
}

// SyncPlanFolder локальное состояние папки для инкрементального прохода.
type SyncPlanFolder struct {
	Name        string `json:"name"`
	UIDValidity uint32 `json:"uid_validity"`
	LastUID     uint32 `json:"last_uid"`
	Total       int    `json:"total"`
	Unread      int    `json:"unread"`
}

// SyncFolderRequest результат IMAP-обхода папки, который core применяет к БД.
type SyncFolderRequest struct {
	AccountID   int64      `json:"account_id"`
	Folder      FolderInfo `json:"folder"`
	UIDValidity uint32     `json:"uid_validity"`
	Envelopes   []Envelope `json:"envelopes"`
	Full        bool       `json:"full"`
	Incremental bool       `json:"incremental"`
}

// SyncFolderResponse ответ core: какие тела ещё нужно догрузить.
type SyncFolderResponse struct {
	FolderID      int64    `json:"folder_id"`
	MissingBodies []uint32 `json:"missing_bodies"`
}

// SyncBodiesRequest сырые письма, скачанные sync-процессом.
type SyncBodiesRequest struct {
	AccountID int64        `json:"account_id"`
	FolderID  int64        `json:"folder_id"`
	Raws      []RawMessage `json:"raws"`
}

// SyncBodiesResponse остаток писем без тела после применения пачки.
type SyncBodiesResponse struct {
	MissingBodies []uint32 `json:"missing_bodies"`
}

// SyncAccountResult итог прохода по ящику для журнала core.
type SyncAccountResult struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
	Error string `json:"error,omitempty"`
}

// SyncFinishRequest завершение прохода: журнал, правила, напоминания, событие.
type SyncFinishRequest struct {
	Accounts []SyncAccountResult `json:"accounts"`
}

// SyncState состояние синхронизации для /api/v1/sync/status.
type SyncState struct {
	Running   bool      `json:"running"`
	LastAt    time.Time `json:"last_at"`
	LastError string    `json:"last_error"`
	Progress  string    `json:"progress"`
}

// SyncTrigger команда core -> sync-процесс: запустить синк. AccountID=0 -
// все ящики, иначе только указанный (и папка, если задана).
type SyncTrigger struct {
	AccountID int64  `json:"account_id,omitempty"`
	Folder    string `json:"folder,omitempty"`
}
