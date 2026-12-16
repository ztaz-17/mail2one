package core

import (
	"context"
	"errors"
	"strings"
	"testing"

	"mail2one/internal/store"
)

// TestDraftAttachmentsRoundTrip: черновик с вложением отдаёт вложение в
// DraftContent, а DraftAttachment возвращает те же байты; композер может
// открыть такой черновик и пересохранить его (F-053).
func TestDraftAttachmentsRoundTrip(t *testing.T) {
	ctx := context.Background()
	svc := newAuthService(t)
	const messageID = "draft-attach@mail2one"
	raw, err := buildMessageWithID("Я", "me@example.org", []string{"to@example.org"}, nil, SendInput{
		AccountID: 1, Subject: "Черновик с файлом", Text: "Текст черновика",
		Attachments: []SendAttachment{{Filename: "отчёт.txt", ContentType: "text/plain", Data: []byte("данные вложения")}},
	}, messageID)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.st.SaveDraft(ctx, store.Draft{
		MessageID: messageID, AccountID: 1, FromName: "Я", FromAddr: "me@example.org",
		ToAddrs: "to@example.org", Subject: "Черновик с файлом", Raw: raw,
	}); err != nil {
		t.Fatal(err)
	}

	content, err := svc.GetDraftContent(ctx, messageID)
	if err != nil {
		t.Fatal(err)
	}
	if !content.HasAttachments || len(content.Attachments) != 1 {
		t.Fatalf("ожидалось одно вложение, получили %+v", content.Attachments)
	}
	att := content.Attachments[0]
	if att.Filename != "отчёт.txt" || att.ContentType != "text/plain" || att.Size != int64(len("данные вложения")) {
		t.Fatalf("неверные метаданные вложения: %+v", att)
	}
	if !strings.Contains(att.URL, "/api/v1/drafts/") || !strings.HasSuffix(att.URL, "/attachments/0") {
		t.Fatalf("неверный URL вложения: %s", att.URL)
	}
	if content.Text == "" || !strings.Contains(content.Text, "Текст черновика") {
		t.Fatalf("текст черновика не вернулся: %q", content.Text)
	}

	data, err := svc.DraftAttachment(ctx, messageID, att.Index)
	if err != nil {
		t.Fatal(err)
	}
	if string(data.Data) != "данные вложения" || data.Filename != "отчёт.txt" {
		t.Fatalf("вложение вернулось не тем: %+v", data)
	}
	if _, err := svc.DraftAttachment(ctx, messageID, 99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("несуществующее вложение: %v", err)
	}
	if _, err := svc.DraftAttachment(ctx, "missing@mail2one", 0); !errors.Is(err, ErrDraftNotFound) {
		t.Fatalf("несуществующий черновик: %v", err)
	}
}
