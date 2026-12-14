package core

import "testing"

func TestDangerousAttachment(t *testing.T) {
	cases := map[string]bool{
		"test.exe":         true,
		"REPORT.DOCM":      true,
		"script.js":        true,
		"photo.jpg":        false,
		"document.pdf":     false,
		"archive.zip":      false,
		"noextension":      false,
		"  evil.BAT  ":     true,
		"presentation.ppt": false,
	}
	for name, want := range cases {
		if got := DangerousAttachment(name); got != want {
			t.Errorf("DangerousAttachment(%q) = %v, want %v", name, got, want)
		}
	}
}
