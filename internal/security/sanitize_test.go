package security

import (
	"strings"
	"testing"
)

func TestSanitizeRemovesActiveContent(t *testing.T) {
	input := `<div onclick="steal()">
		<script>alert(1)</script>
		<a href="javascript:alert(1)">ссылка</a>
		<img src="https://tracker.example/pixel.gif" onerror="alert(1)">
		<iframe src="https://evil.example"></iframe>
		<form action="/x"><input name="q"></form>
		<p style="color: red; position: absolute; background: url(https://evil.example/x)">текст</p>
	</div>`
	out, err := SanitizeHTML(input, SanitizeOptions{})
	if err != nil {
		t.Fatalf("ошибка санитайзера: %v", err)
	}
	for _, banned := range []string{"<script", "onclick", "onerror", "javascript:", "tracker.example", "iframe", "<form", "<input", "url("} {
		if strings.Contains(strings.ToLower(out), banned) {
			t.Errorf("в выводе осталось %q: %s", banned, out)
		}
	}
	if !strings.Contains(out, "текст") {
		t.Errorf("потерян безопасный текст: %s", out)
	}
	if !strings.Contains(out, "color: red") {
		t.Errorf("потеряно безопасное CSS-свойство: %s", out)
	}
}

func TestSanitizeAllowsRemoteImages(t *testing.T) {
	html := `<img src="https://images.example/photo.png" alt="фото">`
	blocked, _ := SanitizeHTML(html, SanitizeOptions{})
	if strings.Contains(blocked, "images.example") {
		t.Errorf("картинка не должна грузиться без разрешения: %s", blocked)
	}
	allowed, _ := SanitizeHTML(html, SanitizeOptions{AllowRemoteImages: true})
	if !strings.Contains(allowed, "https://images.example/photo.png") {
		t.Errorf("картинка должна остаться при разрешении: %s", allowed)
	}
}

func TestSanitizeCID(t *testing.T) {
	html := `<img src="cid:logo@example">`
	out, _ := SanitizeHTML(html, SanitizeOptions{
		RewriteCID: func(cid string) string { return "/api/v1/messages/1/cid/" + cid },
	})
	if !strings.Contains(out, "/api/v1/messages/1/cid/logo@example") {
		t.Errorf("cid не переписан: %s", out)
	}
}

func TestSanitizeAddsLinkRel(t *testing.T) {
	out, _ := SanitizeHTML(`<a href="https://example.com">x</a>`, SanitizeOptions{})
	if !strings.Contains(out, "rel=\"noopener noreferrer\"") || !strings.Contains(out, "target=\"_blank\"") {
		t.Errorf("у ссылки нет безопасных атрибутов: %s", out)
	}
}
