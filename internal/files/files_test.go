package files

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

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
