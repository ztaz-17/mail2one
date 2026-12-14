package core

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"mail2one/internal/platform/config"
	"mail2one/internal/store"
)

func newBrandingService(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "branding.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(st, config.Config{}, nil, nil, log)
}

func TestBrandingDefaultsAndSave(t *testing.T) {
	ctx := context.Background()
	svc := newBrandingService(t)
	brand, err := svc.Branding(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if brand.Title != "mail2one" || brand.Icon != "" {
		t.Fatalf("по умолчанию: %+v", brand)
	}
	if _, err := svc.SaveBranding(ctx, Branding{Title: "  Почта  ", Icon: ""}); err != nil {
		t.Fatal(err)
	}
	brand, err = svc.Branding(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if brand.Title != "Почта" {
		t.Fatalf("название не сохранилось: %+v", brand)
	}
	icon := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', 1, 2, 3})
	if _, err := svc.SaveBranding(ctx, Branding{Title: "Почта", Icon: icon}); err != nil {
		t.Fatal(err)
	}
	brand, err = svc.Branding(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if brand.Icon != icon {
		t.Fatalf("иконка не сохранилась: %q", brand.Icon)
	}
	// Пустое название возвращается к имени по умолчанию.
	if _, err := svc.SaveBranding(ctx, Branding{Title: "   ", Icon: ""}); err != nil {
		t.Fatal(err)
	}
	brand, err = svc.Branding(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if brand.Title != "mail2one" {
		t.Fatalf("пустое название: %+v", brand)
	}
}

func TestBrandingRejectsBadInput(t *testing.T) {
	ctx := context.Background()
	svc := newBrandingService(t)
	longTitle := strings.Repeat("я", 41)
	tooBigIcon := "data:image/png;base64," + base64.StdEncoding.EncodeToString(make([]byte, maxBrandIconSize+1))
	cases := []Branding{
		{Title: longTitle},
		{Title: "Почта", Icon: "https://example.org/icon.png"},
		{Title: "Почта", Icon: "data:text/plain;base64,QQ=="},
		{Title: "Почта", Icon: "data:image/png;base64,@@@"},
		{Title: "Почта", Icon: tooBigIcon},
	}
	for _, input := range cases {
		if _, err := svc.SaveBranding(ctx, input); !errors.Is(err, ErrInvalidBranding) {
			t.Errorf("ожидалась ErrInvalidBranding для %+v, получили %v", input, err)
		}
	}
}
