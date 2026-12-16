package imap

import (
	"errors"
	"testing"

	libimap "github.com/emersion/go-imap/v2"
)

func TestKeywordsSupported(t *testing.T) {
	if !keywordsSupported(nil, []string{"\\Seen"}, nil) {
		t.Fatal("системные флаги не требуют keywords")
	}
	if !keywordsSupported([]libimap.Flag{"\\Seen", "\\*"}, []string{"vazhnoe"}, nil) {
		t.Fatal("\\* разрешает любой keyword")
	}
	if keywordsSupported([]libimap.Flag{"\\Seen", "\\Flagged", "\\Deleted"}, []string{"vazhnoe"}, nil) {
		t.Fatal("без \\* и без keyword в PERMANENTFLAGS метку ставить нельзя")
	}
	if !keywordsSupported([]libimap.Flag{"\\Seen", "vazhnoe"}, []string{"VAZHNOE"}, nil) {
		t.Fatal("уже разрешённый keyword должен приниматься без учёта регистра")
	}
	if keywordsSupported([]libimap.Flag{"dushnyy-klient"}, []string{"vazhnoe"}, nil) {
		t.Fatal("другой keyword не должен считаться разрешённым")
	}
}

func TestCustomFlagsAndRejected(t *testing.T) {
	if hasCustomFlags([]string{"\\Seen", "\\Flagged"}) {
		t.Fatal("системные флаги не keywords")
	}
	if !hasCustomFlags([]string{"\\Seen", "vazhnoe"}) {
		t.Fatal("пользовательский флаг должен считаться keyword")
	}
	if !keywordRejected(errors.New("imap: BAD [PARSE] Unable to parse flag VAZHNOE")) {
		t.Fatal("отказ разбора флага должен распознаваться")
	}
	if keywordRejected(errors.New("imap: connection reset")) {
		t.Fatal("сетевую ошибку нельзя считать отказом keywords")
	}
}
