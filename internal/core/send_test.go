package core

import (
	"testing"

	"mail2one/internal/messages"
)

func TestBuildMessageWithCc(t *testing.T) {
	raw, err := buildMessageWithID("Ящик", "me@example.org", []string{"to@example.org"}, []string{"cc1@example.org", "cc2@example.org"}, SendInput{
		Subject: "Тема", Text: "Текст",
	}, "")
	if err != nil {
		t.Fatalf("сборка: %v", err)
	}
	parsed, err := messages.Parse(raw)
	if err != nil {
		t.Fatalf("разбор: %v", err)
	}
	foundTo, foundCc := "", ""
	for _, header := range parsed.Headers {
		switch header.Name {
		case "To":
			foundTo = header.Value
		case "Cc":
			foundCc = header.Value
		}
	}
	if !containsAll(foundTo, "to@example.org") {
		t.Fatalf("To = %q", foundTo)
	}
	if foundCc == "" || !containsAll(foundCc, "cc1@example.org", "cc2@example.org") {
		t.Fatalf("Cc = %q", foundCc)
	}
}

func containsAll(value string, parts ...string) bool {
	for _, part := range parts {
		found := false
		for i := 0; i+len(part) <= len(value); i++ {
			if value[i:i+len(part)] == part {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
