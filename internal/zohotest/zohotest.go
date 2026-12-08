// Package zohotest is an in-memory fake of Zoho Accounts OAuth for tests:
// authorize (auto-consent redirect), token (authorization_code with PKCE,
// refresh_token), revoke, and the device flow with scripted responses.
package zohotest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
)

// Server is a fake Zoho Accounts server.
type Server struct {
	*httptest.Server

	ClientID     string
	ClientSecret string // if set, required on token/refresh calls
	Location     string // value of `location` on the authorize redirect
	// DeviceScript is consumed one entry per device-token poll: an OAuth
	// error code ("authorization_pending", "slow_down", "other_dc:in",
	// "access_denied") or "ok" to issue tokens.
	DeviceScript []string

	mu        sync.Mutex
	codes     map[string]pending // auth code -> pending grant
	refresh   map[string]bool    // valid refresh tokens
	access    map[string]bool    // valid access tokens
	seq       int
	Calls     map[string]int // endpoint -> count
	Revoked   []string
	LastForms map[string]url.Values // endpoint -> last form
}

type pending struct {
	redirect, challenge, method, scope string
}

// New starts a fake server.
func New(clientID string) *Server {
	s := &Server{ClientID: clientID, codes: map[string]pending{}, refresh: map[string]bool{},
		access: map[string]bool{}, Calls: map[string]int{}, LastForms: map[string]url.Values{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth/v2/auth", s.authorize)
	mux.HandleFunc("/oauth/v2/token", s.token)
	mux.HandleFunc("/oauth/v2/revoke/token", s.revoke)
	mux.HandleFunc("/oauth/v3/device/code", s.deviceCode)
	mux.HandleFunc("/oauth/v3/device/token", s.deviceToken)
	s.Server = httptest.NewServer(mux)
	return s
}

// ValidAccess reports whether tok is a live access token.
func (s *Server) ValidAccess(tok string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.access[tok]
}

// ExpireAll invalidates every access token (simulates expiry server-side).
func (s *Server) ExpireAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access = map[string]bool{}
}

func (s *Server) count(name string, f url.Values) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Calls[name]++
	s.LastForms[name] = f
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func oauthErr(w http.ResponseWriter, code string) {
	// Zoho returns OAuth errors with HTTP 200 and an "error" field.
	writeJSON(w, map[string]string{"error": code})
}

func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s.count("authorize", q)
	if q.Get("client_id") != s.ClientID {
		http.Error(w, "invalid client", http.StatusBadRequest)
		return
	}
	redirect := q.Get("redirect_uri")
	ru, err := url.Parse(redirect)
	if err != nil || redirect == "" {
		http.Error(w, "bad redirect_uri", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.seq++
	code := fmt.Sprintf("code-%d", s.seq)
	s.codes[code] = pending{redirect: redirect, challenge: q.Get("code_challenge"), method: q.Get("code_challenge_method"), scope: q.Get("scope")}
	s.mu.Unlock()
	rq := ru.Query()
	rq.Set("code", code)
	rq.Set("state", q.Get("state"))
	if s.Location != "" {
		rq.Set("location", s.Location)
	}
	rq.Set("accounts-server", s.URL)
	ru.RawQuery = rq.Encode()
	http.Redirect(w, r, ru.String(), http.StatusFound)
}

func (s *Server) checkClient(f url.Values) bool {
	if f.Get("client_id") != s.ClientID {
		return false
	}
	return s.ClientSecret == "" || f.Get("client_secret") == s.ClientSecret
}

func (s *Server) issue(scope string, withRefresh bool) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	at := fmt.Sprintf("access-%d", s.seq)
	s.access[at] = true
	out := map[string]any{"access_token": at, "api_domain": "https://www.zohoapis.com", "token_type": "Bearer", "expires_in": 3600, "scope": scope}
	if withRefresh {
		rt := fmt.Sprintf("refresh-%d", s.seq)
		s.refresh[rt] = true
		out["refresh_token"] = rt
	}
	return out
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f := r.PostForm
	s.count("token:"+f.Get("grant_type"), f)
	if !s.checkClient(f) {
		oauthErr(w, "invalid_client")
		return
	}
	switch f.Get("grant_type") {
	case "authorization_code":
		s.mu.Lock()
		p, ok := s.codes[f.Get("code")]
		delete(s.codes, f.Get("code")) // single use
		s.mu.Unlock()
		if !ok {
			oauthErr(w, "invalid_code")
			return
		}
		if f.Get("redirect_uri") != p.redirect {
			oauthErr(w, "invalid_redirect_uri")
			return
		}
		if p.challenge != "" {
			sum := sha256.Sum256([]byte(f.Get("code_verifier")))
			if p.method != "S256" || base64.RawURLEncoding.EncodeToString(sum[:]) != p.challenge {
				oauthErr(w, "invalid_code_verifier")
				return
			}
		}
		writeJSON(w, s.issue(p.scope, true))
	case "refresh_token":
		s.mu.Lock()
		ok := s.refresh[f.Get("refresh_token")]
		s.mu.Unlock()
		if !ok {
			oauthErr(w, "invalid_code")
			return
		}
		writeJSON(w, s.issue("", false))
	default:
		oauthErr(w, "unsupported_grant_type")
	}
}

func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	tok := r.Form.Get("token")
	s.count("revoke", r.Form)
	// Mirror live Zoho: body-only form, token exactly once, optional
	// token_type=refresh_token, nothing else; otherwise an HTML 400.
	extra := len(r.URL.Query()) > 0
	for k := range r.Form {
		if k != "token" && k != "token_type" {
			extra = true
		}
	}
	if extra || len(r.PostForm["token"]) != 1 ||
		(r.PostForm.Has("token_type") && r.PostForm.Get("token_type") != "refresh_token") {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("<html><body>An error occurred</body></html>"))
		return
	}
	// Authorization: Basic base64(client_id:client_secret); secret may be empty.
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(s.ClientID+":"+s.ClientSecret))
	if r.Header.Get("Authorization") != want {
		w.WriteHeader(http.StatusBadRequest)
		writeJSON(w, map[string]string{"error": "invalid_request", "error_description": "The request is invalid. Ensure client credentials are correct and the token is active."})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.refresh[tok] {
		w.WriteHeader(http.StatusBadRequest)
		writeJSON(w, map[string]string{"error": "invalid_token"})
		return
	}
	delete(s.refresh, tok)
	s.Revoked = append(s.Revoked, tok)
	writeJSON(w, map[string]string{"status": "success"})
}

func (s *Server) deviceCode(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	s.count("device_code", r.PostForm)
	if r.PostForm.Get("client_id") != s.ClientID || r.PostForm.Get("grant_type") != "device_request" {
		oauthErr(w, "invalid_client")
		return
	}
	writeJSON(w, map[string]any{
		"user_code": "ABCD-1234", "device_code": "dev-1",
		"verification_url":          s.URL + "/device",
		"verification_uri_complete": s.URL + "/device?code=ABCD-1234",
		"interval":                  5000, "expires_in": 300000,
	})
}

func (s *Server) deviceToken(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f := r.PostForm
	s.count("device_token", f)
	if !s.checkClient(f) || f.Get("grant_type") != "device_token" || f.Get("code") != "dev-1" {
		oauthErr(w, "invalid_client")
		return
	}
	s.mu.Lock()
	step := "ok"
	if len(s.DeviceScript) > 0 {
		step, s.DeviceScript = s.DeviceScript[0], s.DeviceScript[1:]
	}
	s.mu.Unlock()
	switch {
	case step == "ok":
		writeJSON(w, s.issue("Site24x7.Reports.Read", true))
	case strings.HasPrefix(step, "other_dc:"):
		writeJSON(w, map[string]string{"error": "other_dc", "user_location": strings.TrimPrefix(step, "other_dc:")})
	default:
		oauthErr(w, step)
	}
}
