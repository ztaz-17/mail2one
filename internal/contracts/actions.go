package contracts

// ActionKind вид отложенного действия над письмом. Сеть выполняет sync,
// локальную запись - core; между ними только этот DTO.
type ActionKind string

const (
	ActionFlags    ActionKind = "flags"
	ActionMove     ActionKind = "move"
	ActionDelete   ActionKind = "delete"
	ActionKeywords ActionKind = "keywords"
)

// ActionJob задание sync-процессу: что сделать на почтовом сервере.
// ID и AccountID заполняет core при выдаче из action_queue.
type ActionJob struct {
	ID        int64      `json:"-"`
	AccountID int64      `json:"-"`
	Attempts  int        `json:"-"`
	Kind      ActionKind `json:"kind"`
	Folder    string     `json:"folder,omitempty"`
	UID       uint32     `json:"uid,omitempty"`
	// UIDs нужен для пачки флагов (например, «всё прочитано» в папке).
	UIDs      []uint32 `json:"uids,omitempty"`
	Target    string   `json:"target,omitempty"`
	MessageID string   `json:"message_id,omitempty"`
	Add       []string `json:"add,omitempty"`
	Remove    []string `json:"remove,omitempty"`
}
