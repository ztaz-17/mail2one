package files

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"mail2one/internal/store"
)

func newTestFiles(t *testing.T, limits Limits) (*Service, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(st, dir, limits)
	if err := svc.EnsureStorage(); err != nil {
		t.Fatal(err)
	}
	return svc, st, dir
}

func TestFilesUploadListDownloadDelete(t *testing.T) {
	ctx := context.Background()
	svc, _, dir := newTestFiles(t, Limits{Quota: 1000, MaxFile: 600})
	folder, err := svc.CreateFolder(ctx, 0, "Документы")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateFolder(ctx, 0, "документы"); !errors.Is(err, ErrExists) {
		t.Fatalf("дубль папки без учёта регистра: %v", err)
	}
	if _, err := svc.CreateFolder(ctx, 0, "a/b"); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("папка со слешем: %v", err)
	}
	uploaded, err := svc.Upload(ctx, folder.ID, "Отчёт.txt", "text/plain", strings.NewReader("привет"))
	if err != nil {
		t.Fatal(err)
	}
	if uploaded.Name != "Отчёт.txt" || uploaded.Size != 12 || uploaded.MIME == "" {
		t.Fatalf("файл: %+v", uploaded)
	}
	if _, err := svc.Upload(ctx, folder.ID, "ОТЧЁТ.TXT", "", strings.NewReader("x")); !errors.Is(err, ErrExists) {
		t.Fatalf("дубль файла без учёта регистра: %v", err)
	}
	// Имя из пути сохраняется только как basename.
	evil, err := svc.Upload(ctx, 0, "../../evil.txt", "", strings.NewReader("evil"))
	if err != nil || evil.Name != "evil.txt" {
		t.Fatalf("очистка имени: %+v err=%v", evil, err)
	}
	list, err := svc.List(ctx, folder.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Path) != 1 || list.Path[0].Name != "Документы" || len(list.Files) != 1 || list.Files[0].ID != uploaded.ID {
		t.Fatalf("список: %+v", list)
	}
	if list.Usage.Used != 16 || list.Usage.Quota != 1000 || list.Usage.MaxFile != 600 {
		t.Fatalf("usage: %+v", list.Usage)
	}
	view, file, err := svc.Open(ctx, uploaded.ID)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(file)
	_ = file.Close()
	if string(body) != "привет" || view.Name != "Отчёт.txt" {
		t.Fatalf("скачивание: %q %+v", body, view)
	}
	if err := svc.DeleteFolder(ctx, folder.ID); !errors.Is(err, ErrFolderNotEmpty) {
		t.Fatalf("непустая папка: %v", err)
	}
	if err := svc.DeleteFile(ctx, uploaded.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteFile(ctx, uploaded.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("повторное удаление: %v", err)
	}
	if err := svc.DeleteFolder(ctx, folder.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteFile(ctx, evil.ID); err != nil {
		t.Fatal(err)
	}
	// После удаления не осталось blob-файлов.
	entries, _ := os.ReadDir(dir + "/files/blobs")
	if len(entries) != 0 {
		t.Fatalf("blob остались: %v", entries)
	}
}

func TestFilesLimitsAndRename(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newTestFiles(t, Limits{Quota: 100, MaxFile: 60})
	if _, err := svc.Upload(ctx, 0, "big.bin", "", strings.NewReader(strings.Repeat("x", 61))); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("слишком большой файл: %v", err)
	}
	if _, err := svc.Upload(ctx, 0, "ok.bin", "", strings.NewReader(strings.Repeat("x", 50))); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Upload(ctx, 0, "second.bin", "", strings.NewReader(strings.Repeat("y", 51))); !errors.Is(err, ErrQuota) {
		t.Fatalf("квота: %v", err)
	}
	list, _ := svc.List(ctx, 0)
	if len(list.Files) != 1 || list.Usage.Used != 50 {
		t.Fatalf("после отказа: %+v", list)
	}
	renamed, err := svc.RenameFile(ctx, list.Files[0].ID, "renamed.bin")
	if err != nil || renamed.Name != "renamed.bin" {
		t.Fatalf("переименование: %+v err=%v", renamed, err)
	}
	folder, err := svc.CreateFolder(ctx, 0, "Папка")
	if err != nil {
		t.Fatal(err)
	}
	renamedFolder, err := svc.RenameFolder(ctx, folder.ID, "Новая")
	if err != nil || renamedFolder.Name != "Новая" {
		t.Fatalf("переименование папки: %+v err=%v", renamedFolder, err)
	}
}

type failingReader struct {
	sent bool
}

func (r *failingReader) Read(p []byte) (int, error) {
	if !r.sent {
		r.sent = true
		return copy(p, []byte("partial-data")), nil
	}
	return 0, io.ErrUnexpectedEOF
}

func TestFilesUploadAbortCleansTemp(t *testing.T) {
	ctx := context.Background()
	svc, _, dir := newTestFiles(t, Limits{Quota: 1000, MaxFile: 600})
	if _, err := svc.Upload(ctx, 0, "aborted.bin", "", &failingReader{}); err == nil {
		t.Fatal("обрыв загрузки должен вернуть ошибку")
	}
	for _, sub := range []string{"tmp", "blobs"} {
		entries, err := os.ReadDir(dir + "/files/" + sub)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("после обрыва остались файлы в %s: %v", sub, entries)
		}
	}
}

func TestFilesCleanTemp(t *testing.T) {
	svc, _, dir := newTestFiles(t, Limits{Quota: 1000, MaxFile: 600})
	tmp := dir + "/files/tmp"
	old := tmp + "/multipart-old"
	fresh := tmp + "/upload-fresh.tmp"
	other := tmp + "/keep.txt"
	for _, name := range []string{old, fresh, other} {
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	removed, err := svc.CleanTemp(2 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("удалён должен быть один старый файл: %d", removed)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("старый multipart-* не удалён")
	}
	for _, name := range []string{fresh, other} {
		if _, err := os.Stat(name); err != nil {
			t.Fatalf("не должен удаляться %s: %v", name, err)
		}
	}
	removed, err = svc.CleanTemp(0)
	if err != nil || removed != 1 {
		t.Fatalf("CleanTemp(0): removed=%d err=%v", removed, err)
	}
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Fatal("upload-* не удалён при CleanTemp(0)")
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("посторонний файл не должен удаляться")
	}
}

func TestFilesTrashRestorePurge(t *testing.T) {
	ctx := context.Background()
	svc, _, dir := newTestFiles(t, Limits{Quota: 10000, MaxFile: 1000})
	file, err := svc.Upload(ctx, 0, "отчёт.txt", "text/plain", strings.NewReader("данные"))
	if err != nil {
		t.Fatal(err)
	}
	trashed, err := svc.TrashFile(ctx, file.ID)
	if err != nil || trashed.DeletedAt == "" || trashed.DeleteAfter == "" {
		t.Fatalf("корзина: %+v, %v", trashed, err)
	}
	if list, _ := svc.List(ctx, 0); len(list.Files) != 0 {
		t.Fatalf("файл не должен быть виден в папке: %+v", list.Files)
	}
	trash, err := svc.ListTrash(ctx)
	if err != nil || len(trash) != 1 || trash[0].ID != file.ID {
		t.Fatalf("содержимое корзины: %+v, %v", trash, err)
	}
	restored, err := svc.RestoreFile(ctx, file.ID)
	if err != nil || restored.DeletedAt != "" || restored.Name != "отчёт.txt" {
		t.Fatalf("восстановление: %+v, %v", restored, err)
	}
	if list, _ := svc.List(ctx, 0); len(list.Files) != 1 {
		t.Fatalf("файл не вернулся в папку: %+v", list.Files)
	}
	if _, err := svc.TrashFile(ctx, file.ID); err != nil {
		t.Fatal(err)
	}
	movedToTrash, err := svc.DeleteFileOrTrash(ctx, file.ID)
	if err != nil || movedToTrash {
		t.Fatalf("удаление из корзины должно быть окончательным: moved=%v err=%v", movedToTrash, err)
	}
	if trash, _ := svc.ListTrash(ctx); len(trash) != 0 {
		t.Fatalf("корзина должна опустеть: %+v", trash)
	}
	if entries, _ := os.ReadDir(dir + "/files/blobs"); len(entries) != 0 {
		t.Fatalf("blob не удалён: %v", entries)
	}
}

func TestUploadRetentionFixedAtUpload(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newTestFiles(t, Limits{Quota: 10000, MaxFile: 1000})
	if err := st.SetMeta(ctx, defaultRetentionMeta, "90"); err != nil {
		t.Fatal(err)
	}
	first, err := svc.Upload(ctx, 0, "первый.txt", "text/plain", strings.NewReader("1"))
	if err != nil {
		t.Fatal(err)
	}
	if first.RetentionDays != 90 {
		t.Fatalf("новый файл должен получить срок 90: %d", first.RetentionDays)
	}
	// Меняем общий срок: уже загруженный файл сохраняет свой срок.
	if err := st.SetMeta(ctx, defaultRetentionMeta, "30"); err != nil {
		t.Fatal(err)
	}
	second, err := svc.Upload(ctx, 0, "второй.txt", "text/plain", strings.NewReader("2"))
	if err != nil {
		t.Fatal(err)
	}
	if second.RetentionDays != 30 {
		t.Fatalf("второй файл должен получить 30: %d", second.RetentionDays)
	}
	kept, err := st.GetFile(ctx, first.ID)
	if err != nil || kept.RetentionDays != 90 {
		t.Fatalf("срок первого файла изменился: %+v, %v", kept, err)
	}
	if _, err := svc.UpdateFile(ctx, first.ID, first.Name, intPtr(-1)); !errors.Is(err, ErrInvalidRetention) {
		t.Fatalf("«как в облаке» больше не должно приниматься: %v", err)
	}
	// Старые записи с -1 разово получают текущий общий срок.
	legacy, err := st.CreateFile(ctx, store.FileEntry{
		FolderID: 0, Name: "старый.txt", Size: 1, MIME: "text/plain", Blob: "legacy-blob", RetentionDays: -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	migrated, err := svc.MigrateInheritedRetention(ctx, 180)
	if err != nil || migrated != 1 {
		t.Fatalf("миграция старых сроков: %d, %v", migrated, err)
	}
	old, err := st.GetFile(ctx, legacy.ID)
	if err != nil || old.RetentionDays != 180 {
		t.Fatalf("старый файл после миграции: %+v, %v", old, err)
	}
}

func intPtr(v int) *int { return &v }
