package auth

import (
	"strings"
	"time"
)

// Token is what we persist after a successful login. AccessToken and
// RefreshToken are secrets: never print or log them.
type Token struct {
	AccessToken    string    `json:"access_token"`
	RefreshToken   string    `json:"refresh_token,omitempty"`
	TokenType      string    `json:"token_type,omitempty"`
	ExpiresAt      time.Time `json:"expires_at"`
	Scopes         []string  `json:"scopes,omitempty"`
	DC             string    `json:"dc"`              // e.g. "in"
	AccountsServer string    `json:"accounts_server"` // where refresh/revoke go
	APIDomain      string    `json:"api_domain,omitempty"`
	ClientID       string    `json:"client_id"` // client that issued the token (needed to refresh)
	ObtainedAt     time.Time `json:"obtained_at"`
	Flow           string    `json:"flow,omitempty"` // "browser" or "device"
}

// ExpiringWithin reports whether the access token is missing or expires
// within d.
func (t *Token) ExpiringWithin(d time.Duration, now time.Time) bool {
	return t == nil || t.AccessToken == "" || !now.Add(d).Before(t.ExpiresAt)
}

// DefaultScopes are the read-only Site24x7 scopes s247cli requests.
// Scope names come from the Site24x7 API docs; confirmed in the OAuth spike.
var DefaultScopes = []string{
	"Site24x7.Account.Read",
	"Site24x7.Admin.Read",
	"Site24x7.Reports.Read",
	"Site24x7.Operations.Read",
}

// ParseScopes splits a comma or space separated scope string.
func ParseScopes(s string) []string {
	f := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
	out := f[:0]
	for _, x := range f {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}
