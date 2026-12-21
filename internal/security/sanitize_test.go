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
		AllowInlineImages: true,
		RewriteCID:        func(cid string) string { return "/api/v1/messages/1/cid/" + cid },
	})
	if !strings.Contains(out, "/api/v1/messages/1/cid/logo@example") {
		t.Errorf("cid не переписан: %s", out)
	}
	// При выключенных картинках встроенные тоже скрываются.
	blocked, _ := SanitizeHTML(html, SanitizeOptions{
		RewriteCID: func(cid string) string { return "/api/v1/messages/1/cid/" + cid },
	})
	if strings.Contains(blocked, "cid/") || strings.Contains(blocked, "<img") {
		t.Errorf("встроенная картинка осталась при запрете: %s", blocked)
	}
}

func TestSanitizeAddsLinkRel(t *testing.T) {
	out, _ := SanitizeHTML(`<a href="https://example.com">x</a>`, SanitizeOptions{})
	if !strings.Contains(out, "rel=\"noopener noreferrer\"") || !strings.Contains(out, "target=\"_blank\"") {
		t.Errorf("у ссылки нет безопасных атрибутов: %s", out)
	}
}

func TestSanitizeRewritesRemoteImagesToProxy(t *testing.T) {
	html := `<img src="https://images.example/a.png"><table background="http://images.example/bg.png"><tr><td>x</td></tr></table>`
	out, err := SanitizeHTML(html, SanitizeOptions{
		AllowRemoteImages: true,
		RewriteImage: func(raw string) string {
			return "/mail2one/api/v1/proxy/image?url=" + raw
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `src="/mail2one/api/v1/proxy/image?url=https://images.example/a.png"`) {
		t.Fatalf("img не переписан на прокси: %s", out)
	}
	if !strings.Contains(out, `background="/mail2one/api/v1/proxy/image?url=http://images.example/bg.png"`) {
		t.Fatalf("background не переписан на прокси: %s", out)
	}
	// При запрете картинок не остаётся ни img, ни background.
	blocked, _ := SanitizeHTML(html, SanitizeOptions{RewriteImage: func(raw string) string { return "/proxy" }})
	if strings.Contains(blocked, "images.example") || strings.Contains(blocked, "background=") {
		t.Fatalf("внешние картинки остались при запрете: %s", blocked)
	}
}
