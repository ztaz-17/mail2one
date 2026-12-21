package smtp

import (
	"errors"
	"net/smtp"
	"net/textproto"
	"testing"

	"mail2one/internal/contracts"
)

func TestClassifyDataCloseError(t *testing.T) {
	rejected := &textproto.Error{Code: 550, Msg: "rejected"}
	err := classifyDataCloseError(rejected)
	if contracts.IsAmbiguousSendError(err) {
		t.Fatalf("отказ SMTP не должен считаться неопределённым: %v", err)
	}

	broken := errors.New("unexpected EOF")
	err = classifyDataCloseError(broken)
	if !contracts.IsAmbiguousSendError(err) {
		t.Fatalf("обрыв после точки должен быть неопределённым: %v", err)
	}
}

func TestXOAuth2AuthStart(t *testing.T) {
	auth := &xoauth2Auth{username: "user@example.org", token: "token-1"}
	if _, _, err := auth.Start(&smtp.ServerInfo{Name: "smtp.example", TLS: false}); err == nil {
		t.Fatal("без TLS XOAUTH2 должен отклоняться")
	}
	mech, ir, err := auth.Start(&smtp.ServerInfo{Name: "smtp.example", TLS: true})
	if err != nil {
		t.Fatal(err)
	}
	if mech != "XOAUTH2" || string(ir) != "user=user@example.org\x01auth=Bearer token-1\x01\x01" {
		t.Fatalf("mech=%q ir=%q", mech, ir)
	}
}
