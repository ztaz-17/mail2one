package contracts

// ActionKind вид отложенного действия над письмом. Сеть выполняет sync,
// локальную запись - core; между ними только этот DTO.
type ActionKind string

const (
	ActionFlags         ActionKind = "flags"
	ActionMove          ActionKind = "move"
	ActionDelete        ActionKind = "delete"
	ActionKeywords      ActionKind = "keywords"
	ActionFolderCreate  ActionKind = "folder_create"
	ActionFolderRename  ActionKind = "folder_rename"
	ActionFolderDelete  ActionKind = "folder_delete"
	ActionDraftSave     ActionKind = "draft_save"
	ActionDraftDelete   ActionKind = "draft_delete"
	ActionDraftKeywords ActionKind = "draft_keywords"
)

// ActionJob задание sync-процессу: что сделать на почтовом сервере.
// ID и AccountID заполняет core при выдаче из action_queue.
type ActionJob struct {
	ID        int64      `json:"id"`
	AccountID int64      `json:"account_id"`
	Attempts  int        `json:"attempts"`
	Kind      ActionKind `json:"kind"`
	Folder    string     `json:"folder,omitempty"`
	UID       uint32     `json:"uid,omitempty"`
	// UIDs нужен для пачки флагов (например, «всё прочитано» в папке).
	UIDs      []uint32 `json:"uids,omitempty"`
	Target    string   `json:"target,omitempty"`
	MessageID string   `json:"message_id,omitempty"`
	Add       []string `json:"add,omitempty"`
	Remove    []string `json:"remove,omitempty"`
	// Raw готовое письмо для сохранения черновика на сервере.
	Raw []byte `json:"raw,omitempty"`
}

// ActionFailRequest результат неудачного действия для core.
type ActionFailRequest struct {
	Job       ActionJob `json:"job"`
	Error     string    `json:"error"`
	Permanent bool      `json:"permanent"`
}
