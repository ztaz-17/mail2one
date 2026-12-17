package contracts

// OpMail название операции sync-процесса, которую core вызывает синхронно:
// отправка/черновики/папки/проверка соединения. Долгие действия над письмами
// идут через action_queue, а не сюда.
type MailOp string

const (
	MailOpOpen                   MailOp = "open"
	MailOpListFolders            MailOp = "list_folders"
	MailOpFetchEnvelopes         MailOp = "fetch_envelopes"
	MailOpFetchNewEnvelopes      MailOp = "fetch_new_envelopes"
	MailOpFetchRaw               MailOp = "fetch_raw"
	MailOpSetFlags               MailOp = "set_flags"
	MailOpMove                   MailOp = "move"
	MailOpDelete                 MailOp = "delete"
	MailOpCreateFolder           MailOp = "create_folder"
	MailOpRenameFolder           MailOp = "rename_folder"
	MailOpDeleteFolder           MailOp = "delete_folder"
	MailOpAppend                 MailOp = "append"
	MailOpDeleteByMessageID      MailOp = "delete_by_message_id"
	MailOpSetKeywordsByMessageID MailOp = "set_keywords_by_message_id"
	MailOpWatch                  MailOp = "watch"
	MailOpSMTPSend               MailOp = "smtp_send"
	MailOpSMTPCheck              MailOp = "smtp_check"
	MailOpDetect                 MailOp = "detect"
	MailOpUnsubscribe            MailOp = "unsubscribe"
)

// DetectedServer найденные параметры почтового сервера.
type DetectedServer struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"`
	User     string `json:"user"`
}

// DetectedAccount результат мастера подключения.
type DetectedAccount struct {
	IMAP DetectedServer `json:"imap"`
	SMTP DetectedServer `json:"smtp"`
}

// MailOpRequest одна операция sync-процесса. Account передаётся целиком:
// так работают и проверка нового ящика (его ещё нет в БД), и обычные действия.
type MailOpRequest struct {
	Op        MailOp        `json:"op"`
	Account   AccountConfig `json:"account,omitempty"`
	Folder    string        `json:"folder,omitempty"`
	Folder2   string        `json:"folder2,omitempty"`
	UID       uint32        `json:"uid,omitempty"`
	UIDs      []uint32      `json:"uids,omitempty"`
	MessageID string        `json:"message_id,omitempty"`
	Add       []string      `json:"add,omitempty"`
	Remove    []string      `json:"remove,omitempty"`
	Raw       []byte        `json:"raw,omitempty"`
	Flags     []string      `json:"flags,omitempty"`
	Name      string        `json:"name,omitempty"`
	OldName   string        `json:"old_name,omitempty"`
	NewName   string        `json:"new_name,omitempty"`
	SinceUID  uint32        `json:"since_uid,omitempty"`
	SMTP      ServerConfig  `json:"smtp,omitempty"`
	From      string        `json:"from,omitempty"`
	To        []string      `json:"to,omitempty"`
	Email     string        `json:"email,omitempty"`
	Target    string        `json:"target,omitempty"`
}

// MailOpResponse ответ sync-процесса; поля заполняются по операции.
type MailOpResponse struct {
	Folders   []FolderInfo     `json:"folders,omitempty"`
	Info      FolderInfo       `json:"info,omitempty"`
	Envelopes []Envelope       `json:"envelopes,omitempty"`
	Raws      []RawMessage     `json:"raws,omitempty"`
	Detected  *DetectedAccount `json:"detected,omitempty"`
}
