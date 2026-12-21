package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAccountOAuthAndState(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	accountID, err := st.InsertAccount(ctx, Account{Email: "oauth@example.org", IMAPHost: "h", IMAPPort: 993, SMTPHost: "h", SMTPPort: 465})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetAccountOAuth(ctx, accountID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ожидался ErrNotFound: %v", err)
	}
	expires := time.Now().Add(time.Hour).Truncate(time.Second)
	if err := st.UpsertAccountOAuth(ctx, AccountOAuth{AccountID: accountID, Provider: "google", RefreshToken: "r", AccessToken: "a", ExpiresAt: expires}); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetAccountOAuth(ctx, accountID)
	if err != nil || got.Provider != "google" || got.RefreshToken != "r" || got.AccessToken != "a" || !got.ExpiresAt.Equal(expires) {
		t.Fatalf("oauth: %+v err=%v", got, err)
	}
	// Повторный upsert обновляет токены.
	if err := st.UpsertAccountOAuth(ctx, AccountOAuth{AccountID: accountID, Provider: "google", RefreshToken: "r2", AccessToken: "a2"}); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetAccountOAuth(ctx, accountID)
	if got.RefreshToken != "r2" || got.AccessToken != "a2" {
		t.Fatalf("токены не обновились: %+v", got)
	}

	state := OAuthState{State: "s1", Provider: "google", Verifier: "v", RedirectURI: "https://app/cb", AccountID: accountID, CreatedAt: time.Now()}
	if err := st.SaveOAuthState(ctx, state); err != nil {
		t.Fatal(err)
	}
	consumed, err := st.ConsumeOAuthState(ctx, "s1")
	if err != nil || consumed.Provider != "google" || consumed.Verifier != "v" || consumed.AccountID != accountID {
		t.Fatalf("state: %+v err=%v", consumed, err)
	}
	if _, err := st.ConsumeOAuthState(ctx, "s1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("повторный state должен быть не найден: %v", err)
	}
	// Удаление ящика чистит OAuth.
	if err := st.DeleteAccount(ctx, accountID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetAccountOAuth(ctx, accountID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("oauth не удалён вместе с ящиком: %v", err)
	}
}
