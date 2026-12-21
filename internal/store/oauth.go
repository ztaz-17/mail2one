package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// AccountOAuth OAuth-токены ящика (токены лежат зашифрованными).
type AccountOAuth struct {
	AccountID    int64
	Provider     string
	RefreshToken string
	AccessToken  string
	ExpiresAt    time.Time
	UpdatedAt    time.Time
}

// GetAccountOAuth отдаёт OAuth-запись ящика или ErrNotFound.
func (s *Store) GetAccountOAuth(ctx context.Context, accountID int64) (AccountOAuth, error) {
	var out AccountOAuth
	var expires, updated int64
	err := s.read.QueryRowContext(ctx, `
SELECT account_id, provider, refresh_token, access_token, expires_at, updated_at
FROM account_oauth WHERE account_id = ?`, accountID).Scan(&out.AccountID, &out.Provider, &out.RefreshToken,
		&out.AccessToken, &expires, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountOAuth{}, ErrNotFound
	}
	if err != nil {
		return AccountOAuth{}, fmt.Errorf("store: oauth ящика %d: %w", accountID, err)
	}
	if expires > 0 {
		out.ExpiresAt = time.Unix(expires, 0)
	}
	if updated > 0 {
		out.UpdatedAt = time.Unix(updated, 0)
	}
	return out, nil
}

// UpsertAccountOAuth сохраняет/обновляет OAuth-токены ящика.
func (s *Store) UpsertAccountOAuth(ctx context.Context, o AccountOAuth) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO account_oauth(account_id, provider, refresh_token, access_token, expires_at, updated_at)
VALUES(?, ?, ?, ?, ?, ?)
ON CONFLICT(account_id) DO UPDATE SET
	provider = excluded.provider,
	refresh_token = excluded.refresh_token,
	access_token = excluded.access_token,
	expires_at = excluded.expires_at,
	updated_at = excluded.updated_at`,
			o.AccountID, o.Provider, o.RefreshToken, o.AccessToken, unixOrZero(o.ExpiresAt), time.Now().Unix())
		if err != nil {
			return fmt.Errorf("store: oauth ящика %d: %w", o.AccountID, err)
		}
		return nil
	})
}

// DeleteAccountOAuth удаляет OAuth-токены ящика.
func (s *Store) DeleteAccountOAuth(ctx context.Context, accountID int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM account_oauth WHERE account_id = ?", accountID); err != nil {
			return fmt.Errorf("store: oauth ящика: %w", err)
		}
		return nil
	})
}

// OAuthState незавершённый вход через OAuth.
type OAuthState struct {
	State       string
	Provider    string
	Verifier    string
	RedirectURI string
	AccountID   int64
	CreatedAt   time.Time
}

// SaveOAuthState сохраняет state и заодно чистит просроченные.
func (s *Store) SaveOAuthState(ctx context.Context, st OAuthState) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM oauth_states WHERE created_at < ?", time.Now().Add(-24*time.Hour).Unix()); err != nil {
			return fmt.Errorf("store: чистка oauth state: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO oauth_states(state, provider, verifier, redirect_uri, account_id, created_at)
VALUES(?, ?, ?, ?, ?, ?)`,
			st.State, st.Provider, st.Verifier, st.RedirectURI, st.AccountID, st.CreatedAt.Unix()); err != nil {
			return fmt.Errorf("store: oauth state: %w", err)
		}
		return nil
	})
}

// ConsumeOAuthState атомарно читает и удаляет state: повторный callback по той
// же ссылке уже не пройдёт.
func (s *Store) ConsumeOAuthState(ctx context.Context, state string) (OAuthState, error) {
	var out OAuthState
	var created int64
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
SELECT state, provider, verifier, redirect_uri, account_id, created_at
FROM oauth_states WHERE state = ?`, state).Scan(&out.State, &out.Provider, &out.Verifier, &out.RedirectURI,
			&out.AccountID, &created)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("store: oauth state: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM oauth_states WHERE state = ?", state); err != nil {
			return fmt.Errorf("store: удаление oauth state: %w", err)
		}
		out.CreatedAt = time.Unix(created, 0)
		return nil
	})
	if err != nil {
		return OAuthState{}, err
	}
	return out, nil
}

func unixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}
