package imap

import "testing"

func TestHeaderWordDecoderKoi8r(t *testing.T) {
	raw := "=?koi8-r?B?9NLFws/Xwc7JxSDPwiDP0MzB1MUg2sHEz8zWxc7Oz9PUySDawSDV0w==?= =?koi8-r?B?zNXHySDv7+8gIvXrICLwwdLLz9fB0SI=?="
	want := `Требование об оплате задолженности за услуги ООО "УК "Парковая"`
	got, err := headerWordDecoder.DecodeHeader(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("тема %q, ожидали %q", got, want)
	}
}
