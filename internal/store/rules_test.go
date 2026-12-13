package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestRuleMatchesAndRuns(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "rules.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	accountID, _ := st.InsertAccount(ctx, Account{Email: "r@example.org", IMAPHost: "h", IMAPPort: 993, SMTPHost: "h", SMTPPort: 465})
	folderID, _ := st.UpsertFolder(ctx, Folder{AccountID: accountID, Name: "INBOX", Role: "inbox", UIDValidity: 1})
	m1, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: folderID, UID: 1, Subject: "Счёт за ноябрь"})
	m2, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: folderID, UID: 2, Subject: "Новость"})
	_ = m2

	attach := true
	ruleID, err := st.CreateRule(ctx, Rule{
		Name: "Счета", Enabled: true,
		Conditions: RuleConditions{Subject: "Счёт", HasAttach: &attach},
		Actions:    []RuleAction{{Type: "star"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rule, err := st.GetRule(ctx, ruleID)
	if err != nil {
		t.Fatal(err)
	}
	// у письма нет вложения: под правило не попадает
	if count, _ := st.CountRuleMatches(ctx, rule); count != 0 {
		t.Fatalf("ожидали 0 совпадений, получили %d", count)
	}
	if err := st.SetBody(ctx, m1, []byte("raw"), "счёт", true); err != nil {
		t.Fatal(err)
	}
	if count, _ := st.CountRuleMatches(ctx, rule); count != 1 {
		t.Fatalf("ожидали 1 совпадение, получили %d", count)
	}
	list, err := st.ListRuleMatches(ctx, rule, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != m1 {
		t.Fatalf("не то письмо: %+v", list)
	}
	if err := st.RecordRuleRun(ctx, ruleID, m1); err != nil {
		t.Fatal(err)
	}
	if count, _ := st.CountRuleMatches(ctx, rule); count != 0 {
		t.Fatalf("после прогона ожидали 0, получили %d", count)
	}
	if err := st.SetRuleEnabled(ctx, ruleID, false); err != nil {
		t.Fatal(err)
	}
	rule, _ = st.GetRule(ctx, ruleID)
	if rule.Enabled {
		t.Fatal("правило должно быть выключено")
	}
	if err := st.DeleteRule(ctx, ruleID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetRule(ctx, ruleID); err != ErrNotFound {
		t.Fatalf("ожидали ErrNotFound, получили %v", err)
	}
}
