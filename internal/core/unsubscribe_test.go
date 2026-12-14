package core

import "testing"

func TestUnsubscribeURLs(t *testing.T) {
	header := `<http://example.org/unsub?a=1>, <mailto:unsub@example.org?subject=stop>, <https://example.net/u/abc>`
	got := unsubscribeURLs(header)
	if len(got) != 2 || got[0] != "http://example.org/unsub?a=1" || got[1] != "https://example.net/u/abc" {
		t.Fatalf("получено %v", got)
	}
}

func TestValidatePublicURL(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"http://127.0.0.1/unsub", false},
		{"http://localhost/unsub", false},
		{"http://10.0.0.5/unsub", false},
		{"http://192.168.1.1/unsub", false},
		{"ftp://example.org/unsub", false},
		{"https://example.org:8443/unsub", false},
		{"https://example.org/unsub", true},
	}
	for _, item := range cases {
		err := validatePublicURL(item.url)
		if (err == nil) != item.want {
			t.Errorf("validatePublicURL(%q) ошибка=%v, ожидали допустимость=%v", item.url, err, item.want)
		}
	}
}
