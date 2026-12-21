package core

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"mail2one/internal/files"
	"mail2one/internal/messages"
	"mail2one/internal/platform/config"
	"mail2one/internal/store"
)

func newCloudTestService(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "cloud.db"))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := New(st, config.Config{DataDir: dir, BasePath: "/mail2one"}, nil, nil, log)
	if err := svc.Files().EnsureStorage(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		svc.WaitBackground()
		_ = st.Close()
	})
	return svc
}

func TestCloudAttachmentsBlockRoundTrip(t *testing.T) {
	links := []CloudAttachmentView{{
		FileID: 7, Name: "отчёт <2026>.pdf", Size: 12 * 1024 * 1024,
		Token: "tok123", URL: "https://mail.unr.ru/api/v1/public/files/tok123",
		ExpiresAt: "2027-01-20T10:00:00Z",
	}}
	raw, err := buildMessageWithID("Я", "me@example.org", []string{"to@example.org"}, nil, SendInput{
		AccountID: 1, Subject: "Файл в облаке", Text: "Смотри файл", HTML: "<p>Смотри файл</p>",
		CloudLinks: links, Locale: "ru",
	}, "cloud@mail2one")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := messages.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(parsed.HTML, "m2o-cloud-attachment") || !strings.Contains(parsed.HTML, "Файлы в облаке") {
		t.Fatalf("в HTML нет плашки: %s", parsed.HTML)
	}
	if !strings.Contains(parsed.Text, "Файлы в облаке:") || !strings.Contains(parsed.Text, "https://mail.unr.ru/api/v1/public/files/tok123") {
		t.Fatalf("в тексте нет ссылки: %s", parsed.Text)
	}
	cleanHTML, cleanText, got := extractCloudAttachments(parsed.HTML, parsed.Text)
	if len(got) != 1 || got[0].FileID != 7 || got[0].Name != "отчёт <2026>.pdf" || got[0].Token != "tok123" {
		t.Fatalf("метаданные плашки: %+v", got)
	}
	if strings.Contains(cleanHTML, "m2o-cloud") || strings.Contains(cleanHTML, "Файлы в облаке") {
		t.Fatalf("плашка не вырезана из HTML: %s", cleanHTML)
	}
	if strings.Contains(cleanText, "Файлы в облаке") || !strings.Contains(cleanText, "Смотри файл") {
		t.Fatalf("плашка не вырезана из текста: %q", cleanText)
	}
}

func TestCloudAttachmentsEmptyBodyRoundTrip(t *testing.T) {
	links := []CloudAttachmentView{{
		FileID: 3, Name: "big.bin", Size: 1024, Token: "t3",
		URL: "https://mail.unr.ru/api/v1/public/files/t3",
	}}
	raw, err := buildMessageWithID("Я", "me@example.org", []string{"to@example.org"}, nil, SendInput{
		CloudLinks: links, Locale: "ru",
	}, "cloud-empty@mail2one")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := messages.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	_, cleanText, got := extractCloudAttachments(parsed.HTML, parsed.Text)
	if len(got) != 1 || strings.Contains(cleanText, "Файлы в облаке") {
		t.Fatalf("пустое тело с плашкой: text=%q links=%+v", cleanText, got)
	}
}

func TestCloudAttachmentsEnglishLabels(t *testing.T) {
	links := []CloudAttachmentView{{
		FileID: 1, Name: "report.pdf", Size: 2048, Token: "t",
		URL: "https://mail.unr.ru/api/v1/public/files/t", ExpiresAt: "2027-01-20T10:00:00Z",
	}}
	raw, err := buildMessageWithID("Me", "me@example.org", []string{"to@example.org"}, nil, SendInput{
		Text: "See file", HTML: "<p>See file</p>", CloudLinks: links, Locale: "en",
	}, "cloud-en@mail2one")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := messages.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(parsed.HTML, "Files in the cloud") || !strings.Contains(parsed.HTML, "Link valid until Jan 20, 2027") {
		t.Fatalf("английская плашка: %s", parsed.HTML)
	}
	_, cleanText, got := extractCloudAttachments(parsed.HTML, parsed.Text)
	if len(got) != 1 || strings.Contains(cleanText, "Files in the cloud") {
		t.Fatalf("английская плашка не вырезана: %q", cleanText)
	}
}

func TestCloudLinkRetentionAndDownload(t *testing.T) {
	ctx := context.Background()
	svc := newCloudTestService(t)
	folder, err := svc.EnsureAttachmentsFolder(ctx, "ru")
	if err != nil || folder.Name != "Вложения" {
		t.Fatalf("папка вложений: %+v, %v", folder, err)
	}
	// Повторный вызов с английской локалью не создаёт вторую папку.
	enFolder, err := svc.EnsureAttachmentsFolder(ctx, "en")
	if err != nil || enFolder.ID != folder.ID {
		t.Fatalf("папка должна переиспользоваться: %+v, %v", enFolder, err)
	}
	file, err := svc.Files().UploadAttachment(ctx, folder.ID, "договор.pdf", "application/pdf", strings.NewReader("PDF-DATA"))
	if err != nil {
		t.Fatal(err)
	}
	link, err := svc.CreateFileLink(ctx, file.ID, "https://mail.unr.ru")
	if err != nil {
		t.Fatal(err)
	}
	if link.URL != "https://mail.unr.ru/api/v1/public/files/"+link.Token || link.ExpiresAt == "" {
		t.Fatalf("ссылка: %+v", link)
	}
	view, f, err := svc.PublicFile(ctx, link.Token)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(f)
	_ = f.Close()
	if view.Name != "договор.pdf" || string(data) != "PDF-DATA" {
		t.Fatalf("скачивание: %+v %q", view, data)
	}
	resolved, err := svc.ResolveCloudAttachments(ctx, []CloudAttachmentRef{{FileID: file.ID, Token: link.Token}}, "https://mail.unr.ru")
	if err != nil || len(resolved) != 1 || resolved[0].Name != "договор.pdf" {
		t.Fatalf("разрешение вложения: %+v, %v", resolved, err)
	}
	if _, err := svc.ResolveCloudAttachments(ctx, []CloudAttachmentRef{{FileID: file.ID + 1, Token: link.Token}}, "https://mail.unr.ru"); err == nil {
		t.Fatal("чужой file_id должен отклоняться")
	}
	// Индивидуальный срок файла переопределяет общий: 90 дней.
	updated, err := svc.Files().UpdateFile(ctx, file.ID, "договор.pdf", intPtr(90))
	if err != nil || updated.RetentionDays != 90 {
		t.Fatalf("срок файла: %+v, %v", updated, err)
	}
	override, err := svc.CreateFileLink(ctx, file.ID, "https://mail.unr.ru")
	if err != nil || override.ExpiresAt == "" || !strings.HasPrefix(override.ExpiresAt, "2027-") {
		t.Fatalf("ссылка с индивидуальным сроком: %+v, %v", override, err)
	}
	// «Не удалять» у файла: ссылка без срока, даже если общий срок 30.
	if _, err := svc.Files().UpdateFile(ctx, file.ID, "договор.pdf", intPtr(0)); err != nil {
		t.Fatal(err)
	}
	forever, err := svc.CreateFileLink(ctx, file.ID, "https://mail.unr.ru")
	if err != nil || forever.ExpiresAt != "" {
		t.Fatalf("бессрочная ссылка файла: %+v, %v", forever, err)
	}
	if _, err := svc.Files().UpdateFile(ctx, file.ID, "договор.pdf", intPtr(45)); !errors.Is(err, files.ErrInvalidRetention) {
		t.Fatalf("недопустимый срок файла: %v", err)
	}
	// «Не удалять» глобально: у новой ссылки нет срока.
	// Корзина облака: ссылка умирает сразу, восстановление возвращает файл,
	// но старая ссылка уже не работает.
	if _, err := svc.Files().TrashFile(ctx, file.ID); err != nil {
		t.Fatal(err)
	}
	if _, f, err := svc.PublicFile(ctx, link.Token); err == nil {
		_ = f.Close()
		t.Fatal("ссылка на файл в корзине не должна работать")
	}
	if _, err := svc.ResolveCloudAttachments(ctx, []CloudAttachmentRef{{FileID: file.ID, Token: link.Token}}, "https://mail.unr.ru"); !errors.Is(err, ErrCloudAttachment) {
		t.Fatalf("вложение из корзины должно отклоняться: %v", err)
	}
	if _, err := svc.Files().RestoreFile(ctx, file.ID); err != nil {
		t.Fatal(err)
	}
	if _, f, err := svc.PublicFile(ctx, link.Token); err == nil {
		_ = f.Close()
		t.Fatal("старая ссылка не должна оживать после восстановления")
	}
	if _, err := svc.Files().UpdateFile(ctx, file.ID, "договор.pdf", intPtr(0)); err != nil {
		t.Fatal(err)
	}
	restoredLink, err := svc.CreateFileLink(ctx, file.ID, "https://mail.unr.ru")
	if err != nil {
		t.Fatal(err)
	}
	if _, f, err := svc.PublicFile(ctx, restoredLink.Token); err != nil {
		t.Fatalf("новая ссылка после восстановления: %v", err)
	} else {
		_ = f.Close()
	}

	if _, _, err := svc.SetFilesRetentionDays(ctx, 0); err != nil {
		t.Fatal(err)
	}
	foreverGlobal, err := svc.CreateFileLink(ctx, file.ID, "https://mail.unr.ru")
	if err != nil || foreverGlobal.ExpiresAt != "" {
		t.Fatalf("бессрочная ссылка: %+v, %v", foreverGlobal, err)
	}
	if _, _, err := svc.SetFilesRetentionDays(ctx, 45); err == nil {
		t.Fatal("недопустимый срок должен отклоняться")
	}
}

func intPtr(v int) *int { return &v }
