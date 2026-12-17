package detect

import "testing"

func TestBuildCandidates(t *testing.T) {
	candidates := buildCandidates("example.org", []string{"mx2.example.org", "mx1.example.org"}, "imap", []int{993, 143}, []string{"ssl", "starttls"})
	wantHosts := []string{"imap.example.org", "mail.example.org", "mx2.example.org", "mx1.example.org", "example.org"}
	if len(candidates) != len(wantHosts)*2 {
		t.Fatalf("кандидатов %d, ждали %d", len(candidates), len(wantHosts)*2)
	}
	for index, host := range wantHosts {
		first := candidates[index*2]
		second := candidates[index*2+1]
		if first.host != host || first.port != 993 || first.sec != "ssl" {
			t.Errorf("хост %d: %+v", index, first)
		}
		if second.host != host || second.port != 143 || second.sec != "starttls" {
			t.Errorf("хост %d второй порт: %+v", index, second)
		}
	}
}
