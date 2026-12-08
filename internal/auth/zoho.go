package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Zoho is a minimal client for Zoho Accounts OAuth endpoints.
// Docs: https://www.zoho.com/accounts/protocol/oauth.html
type Zoho struct {
	HTTP         *http.Client
	AccountsURL  string // e.g. https://accounts.zoho.com
	ClientID     string
	ClientSecret string // optional: empty for public (Mobile/Desktop + PKCE) clients
	Now          func() time.Time
}

// OAuthError is an error returned by Zoho Accounts, e.g. {"error":"invalid_code"}.
type OAuthError struct {
	Code         string `json:"error"`
	Description  string `json:"error_description,omitempty"`
	UserLocation string `json:"user_location,omitempty"` // device flow other_dc
	HTTPStatus   int    `json:"-"`
}

func (e *OAuthError) Error() string {
	if e.Description != "" {
		return "zoho oauth: " + e.Code + ": " + e.Description
	}
	return "zoho oauth: " + e.Code
}

// tokenResponse is Zoho's token endpoint response.
type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	APIDomain    string `json:"api_domain"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"` // seconds
	Scope        string `json:"scope"`
	OAuthError
}

func (z *Zoho) now() time.Time {
	if z.Now != nil {
		return z.Now()
	}
	return time.Now()
}

func (z *Zoho) client() *http.Client {
	if z.HTTP != nil {
		return z.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (z *Zoho) endpoint(p string) string {
	return strings.TrimRight(z.AccountsURL, "/") + p
}

// AuthURL builds the browser authorization URL (authorization code + PKCE).
func (z *Zoho) AuthURL(redirectURI, state string, scopes []string, pk PKCE) string {
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", z.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", strings.Join(scopes, ","))
	q.Set("access_type", "offline")
	q.Set("prompt", "consent")
	q.Set("state", state)
	q.Set("code_challenge", pk.Challenge)
	q.Set("code_challenge_method", pk.Method)
	return z.endpoint("/oauth/v2/auth") + "?" + q.Encode()
}

// Exchange trades an authorization code for tokens.
func (z *Zoho) Exchange(ctx context.Context, code, redirectURI, verifier string) (*Token, error) {
	f := url.Values{}
	f.Set("grant_type", "authorization_code")
	f.Set("client_id", z.ClientID)
	if z.ClientSecret != "" {
		f.Set("client_secret", z.ClientSecret)
	}
	f.Set("code", code)
	f.Set("redirect_uri", redirectURI)
	if verifier != "" {
		f.Set("code_verifier", verifier)
	}
	return z.tokenRequest(ctx, "/oauth/v2/token", f)
}

// Refresh gets a new access token. The refresh token is kept from the old
// token because Zoho does not return a new one on refresh.
func (z *Zoho) Refresh(ctx context.Context, old *Token) (*Token, error) {
	if old == nil || old.RefreshToken == "" {
		return nil, errors.New("no refresh token stored; run `s247cli auth login`")
	}
	f := url.Values{}
	f.Set("grant_type", "refresh_token")
	f.Set("client_id", z.ClientID)
	if z.ClientSecret != "" {
		f.Set("client_secret", z.ClientSecret)
	}
	f.Set("refresh_token", old.RefreshToken)
	t, err := z.tokenRequest(ctx, "/oauth/v2/token", f)
	if err != nil {
		return nil, err
	}
	t.RefreshToken = old.RefreshToken
	if len(t.Scopes) == 0 {
		t.Scopes = old.Scopes
	}
	if t.APIDomain == "" {
		t.APIDomain = old.APIDomain
	}
	t.DC, t.Flow = old.DC, old.Flow
	return t, nil
}

// Revoke invalidates a refresh token (and the access tokens issued from it).
//
// Per https://www.zoho.com/developer/oauth/revoke-oauth-token.html:
// POST /oauth/v2/revoke/token, header Authorization: Basic
// base64(client_id:client_secret), form body token=...&token_type=refresh_token.
// The secret may be empty for client-based apps, giving base64("client_id:").
// The Site24x7 docs' /oauth/v2/token/revoke is tried only if the first 404s.
//
// Live check (accounts.zoho.in, 2026-12-08): sending the token twice (query
// and body) or client_id as a parameter makes Zoho answer HTTP 400 with an
// HTML page; without the Basic header it answers invalid_request.
func (z *Zoho) Revoke(ctx context.Context, refreshToken string) error {
	if refreshToken == "" {
		return nil
	}
	var lastErr error
	for _, p := range []string{"/oauth/v2/revoke/token", "/oauth/v2/token/revoke"} {
		f := url.Values{}
		f.Set("token", refreshToken)
		f.Set("token_type", "refresh_token")
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, z.endpoint(p), strings.NewReader(f.Encode()))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", BasicAuth(z.ClientID, z.ClientSecret))
		resp, err := z.client().Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			lastErr = fmt.Errorf("revoke endpoint %s not found", p)
			continue
		}
		var e OAuthError
		_ = json.Unmarshal(body, &e)
		if resp.StatusCode >= 300 || e.Code != "" {
			if e.Code == "" {
				e.Code = "revoke_failed"
			}
			if e.Description == "" {
				snippet := strings.TrimSpace(string(body))
				if len(snippet) > 200 {
					snippet = snippet[:200]
				}
				e.Description = fmt.Sprintf("HTTP %d from %s: %s", resp.StatusCode, p, snippet)
			}
			e.HTTPStatus = resp.StatusCode
			return &e
		}
		return nil
	}
	return lastErr
}

func (z *Zoho) tokenRequest(ctx context.Context, path string, form url.Values) (*Token, error) {
	var tr tokenResponse
	status, err := z.postForm(ctx, path, form, &tr)
	if err != nil {
		return nil, err
	}
	if tr.Code != "" || status >= 300 || tr.AccessToken == "" {
		e := tr.OAuthError
		if e.Code == "" {
			e.Code = "token_request_failed"
		}
		e.HTTPStatus = status
		return nil, &e
	}
	now := z.now()
	exp := tr.ExpiresIn
	if exp <= 0 {
		exp = 3600
	}
	if exp > 100000 { // some Zoho responses use milliseconds (expires_in_sec missing)
		exp /= 1000
	}
	return &Token{
		AccessToken:    tr.AccessToken,
		RefreshToken:   tr.RefreshToken,
		TokenType:      tr.TokenType,
		APIDomain:      tr.APIDomain,
		ExpiresAt:      now.Add(time.Duration(exp) * time.Second),
		Scopes:         ParseScopes(tr.Scope),
		AccountsServer: strings.TrimRight(z.AccountsURL, "/"),
		ClientID:       z.ClientID,
		ObtainedAt:     now,
	}, nil
}

func (z *Zoho) postForm(ctx context.Context, path string, form url.Values, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, z.endpoint(path), strings.NewReader(form.Encode()))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := z.client().Do(req)
	if err != nil {
		return 0, fmt.Errorf("contacting %s: %w", z.AccountsURL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return resp.StatusCode, fmt.Errorf("unexpected response from %s (HTTP %d): not JSON", z.AccountsURL, resp.StatusCode)
	}
	return resp.StatusCode, nil
}

// DeviceCode is the response of the device authorization request.
type DeviceCode struct {
	UserCode                string `json:"user_code"`
	DeviceCode              string `json:"device_code"`
	VerificationURL         string `json:"verification_url"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	IntervalRaw             int64  `json:"interval"`   // Zoho example: 5000 (ms)
	ExpiresInRaw            int64  `json:"expires_in"` // Zoho example: 300000 (ms)
	OAuthError
}

// Interval returns the polling interval. Zoho's docs show milliseconds
// (5000); values under 100 are treated as seconds. Minimum 5s per docs.
func (d *DeviceCode) Interval() time.Duration {
	return msOrSec(d.IntervalRaw, 5*time.Second, 5*time.Second)
}

// ExpiresIn returns how long the user code is valid.
func (d *DeviceCode) ExpiresIn() time.Duration {
	return msOrSec(d.ExpiresInRaw, 5*time.Minute, time.Second)
}

func msOrSec(v int64, def, min time.Duration) time.Duration {
	var d time.Duration
	switch {
	case v <= 0:
		d = def
	case v < 1000:
		d = time.Duration(v) * time.Second
	default:
		d = time.Duration(v) * time.Millisecond
	}
	if d < min {
		d = min
	}
	return d
}

// StartDevice begins the device flow (POST /oauth/v3/device/code).
func (z *Zoho) StartDevice(ctx context.Context, scopes []string) (*DeviceCode, error) {
	f := url.Values{}
	f.Set("client_id", z.ClientID)
	f.Set("grant_type", "device_request")
	f.Set("scope", strings.Join(scopes, ","))
	f.Set("access_type", "offline")
	f.Set("prompt", "consent")
	var dc DeviceCode
	status, err := z.postForm(ctx, "/oauth/v3/device/code", f, &dc)
	if err != nil {
		return nil, err
	}
	if dc.Code != "" || status >= 300 || dc.DeviceCode == "" {
		e := dc.OAuthError
		if e.Code == "" {
			e.Code = "device_request_failed"
		}
		e.HTTPStatus = status
		return nil, &e
	}
	return &dc, nil
}

// LocationResolver maps Zoho's user_location (device flow other_dc) to an
// Accounts URL.
type LocationResolver func(location string) (accountsURL string, ok bool)

// PollDevice polls /oauth/v3/device/token until the user approves, the code
// expires, or ctx ends. It handles authorization_pending, slow_down and
// other_dc (switching AccountsURL to the user's data center).
func (z *Zoho) PollDevice(ctx context.Context, dc *DeviceCode, resolve LocationResolver, sleep func(context.Context, time.Duration) error) (*Token, error) {
	if sleep == nil {
		sleep = sleepCtx
	}
	interval := dc.Interval()
	deadline := z.now().Add(dc.ExpiresIn())
	for {
		if err := sleep(ctx, interval); err != nil {
			return nil, err
		}
		if z.now().After(deadline) {
			return nil, &OAuthError{Code: "expired", Description: "the device code expired before it was approved; run login again"}
		}
		f := url.Values{}
		f.Set("client_id", z.ClientID)
		if z.ClientSecret != "" {
			f.Set("client_secret", z.ClientSecret)
		}
		f.Set("grant_type", "device_token")
		f.Set("code", dc.DeviceCode)
		t, err := z.tokenRequest(ctx, "/oauth/v3/device/token", f)
		if err == nil {
			return t, nil
		}
		var oe *OAuthError
		if !errors.As(err, &oe) {
			return nil, err
		}
		switch oe.Code {
		case "authorization_pending":
			continue
		case "slow_down":
			interval += 5 * time.Second
			continue
		case "other_dc":
			u, ok := "", false
			if resolve != nil {
				u, ok = resolve(oe.UserLocation)
			}
			if !ok {
				return nil, fmt.Errorf("account is in data center %q which s247cli does not know", oe.UserLocation)
			}
			z.AccountsURL = u
			continue
		default:
			return nil, oe
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// BasicAuth builds the Authorization header Zoho's revoke endpoint expects:
// "Basic " + base64(client_id + ":" + client_secret). The secret may be empty.
func BasicAuth(clientID, clientSecret string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(clientID+":"+clientSecret))
}
