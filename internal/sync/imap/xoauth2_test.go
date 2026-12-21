package imap

import "testing"

func TestXOAuth2Start(t *testing.T) {
	auth := &xoauth2{username: "user@example.org", token: "token-1"}
	mech, ir, err := auth.Start()
	if err != nil {
		t.Fatal(err)
	}
	if mech != "XOAUTH2" || string(ir) != "user=user@example.org\x01auth=Bearer token-1\x01\x01" {
		t.Fatalf("mech=%q ir=%q", mech, ir)
	}
	resp, err := auth.Next([]byte("error"))
	if err != nil || len(resp) != 0 {
		t.Fatalf("Next: %q %v", resp, err)
	}
}
