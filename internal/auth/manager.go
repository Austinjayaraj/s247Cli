package auth

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// Manager hands out valid access tokens for a profile, refreshing them
// shortly before they expire.
type Manager struct {
	Store        Store
	Profile      string
	ClientSecret string // used for refresh when the client is confidential
	HTTP         *http.Client
	Now          func() time.Time
	// EnvToken, when set (S247_ACCESS_TOKEN), is used as-is and never refreshed.
	EnvToken string
	EnvDC    string
	// AccountsURL overrides the stored accounts server (tests only).
	AccountsURL string
}

// RefreshSkew is how long before expiry a token is refreshed.
const RefreshSkew = 60 * time.Second

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// Current returns the stored token without refreshing.
func (m *Manager) Current() (*Token, string, error) {
	if m.EnvToken != "" {
		return &Token{AccessToken: m.EnvToken, DC: m.EnvDC, Flow: "env"}, "env", nil
	}
	t, err := m.Store.Load(m.Profile)
	if err != nil {
		return nil, "", err
	}
	return t, m.Store.Name(), nil
}

// Token returns a token that is valid for at least RefreshSkew, refreshing
// and saving it if needed. force refreshes unconditionally (used after a 401).
func (m *Manager) Token(ctx context.Context, force bool) (*Token, error) {
	t, src, err := m.Current()
	if err != nil {
		return nil, err
	}
	if src == "env" {
		if force {
			return nil, errors.New("S247_ACCESS_TOKEN was rejected and cannot be refreshed")
		}
		return t, nil
	}
	if !force && !t.ExpiringWithin(RefreshSkew, m.now()) {
		return t, nil
	}
	return m.Refresh(ctx, t)
}

// Refresh refreshes t and saves the result.
func (m *Manager) Refresh(ctx context.Context, t *Token) (*Token, error) {
	accounts := t.AccountsServer
	if m.AccountsURL != "" {
		accounts = m.AccountsURL
	}
	z := &Zoho{HTTP: m.HTTP, AccountsURL: accounts, ClientID: t.ClientID, ClientSecret: m.ClientSecret, Now: m.Now}
	nt, err := z.Refresh(ctx, t)
	if err != nil {
		return nil, err
	}
	nt.AccountsServer = t.AccountsServer
	if err := m.Store.Save(m.Profile, nt); err != nil {
		return nil, err
	}
	return nt, nil
}
