package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Austinjayaraj/s247Cli/internal/dc"
)

// Event is a progress notice for the person (or agent) running login.
// The CLI renders events on stderr; they never go to stdout.
type Event struct {
	Type            string `json:"event"` // open_browser, browser_unavailable, port_busy, device_code, waiting
	Message         string `json:"message"`
	URL             string `json:"url,omitempty"`
	UserCode        string `json:"user_code,omitempty"`
	ExpiresInSecond int    `json:"expires_in_sec,omitempty"`
	// CodeInURL is true when URL already carries the code (Zoho's
	// verification_uri_complete), so the user only has to approve.
	CodeInURL bool `json:"code_in_url,omitempty"`
}

// LoginOptions configures Login. Zero values pick sensible defaults.
type LoginOptions struct {
	DC           dc.DC
	ClientID     string
	ClientSecret string // optional
	Scopes       []string
	Port         int  // loopback port; default DefaultCallbackPort
	ForceDevice  bool // --device
	NoBrowser    bool // --no-browser
	Timeout      time.Duration

	// Hooks (tests override these).
	HTTP             *http.Client
	Notify           func(Event)
	OpenBrowser      func(url string) error
	BrowserAvailable func() (bool, string)
	Sleep            func(context.Context, time.Duration) error
	// AccountsURL overrides the DC's Accounts URL and disables trusting the
	// callback's accounts-server (used with the mock server in tests).
	AccountsURL string
}

func (o *LoginOptions) defaults() {
	if o.Port == 0 {
		o.Port = DefaultCallbackPort
	}
	if o.Timeout == 0 {
		o.Timeout = 5 * time.Minute
	}
	if len(o.Scopes) == 0 {
		o.Scopes = DefaultScopes
	}
	if o.Notify == nil {
		o.Notify = func(Event) {}
	}
	if o.OpenBrowser == nil {
		o.OpenBrowser = OpenBrowser
	}
	if o.BrowserAvailable == nil {
		o.BrowserAvailable = func() (bool, string) { return true, "" }
	}
}

// ErrNoClientID is returned when no OAuth client ID is configured.
var ErrNoClientID = errors.New("no OAuth client ID configured")

// Login runs the browser flow (auth code + PKCE on a loopback port) and
// falls back to the device flow when no browser is available or the port is
// busy. It returns the token; the caller stores it.
func Login(ctx context.Context, o LoginOptions) (*Token, error) {
	o.defaults()
	if o.ClientID == "" {
		return nil, ErrNoClientID
	}
	accounts := o.DC.AccountsURL
	if o.AccountsURL != "" {
		accounts = o.AccountsURL
	}
	z := &Zoho{HTTP: o.HTTP, AccountsURL: accounts, ClientID: o.ClientID, ClientSecret: o.ClientSecret}

	if !o.ForceDevice {
		ok, why := o.BrowserAvailable()
		if o.NoBrowser {
			ok, why = false, "--no-browser was given"
		}
		if ok {
			lb, err := ListenLoopback(o.Port)
			if err == nil {
				defer lb.Close()
				return browserLogin(ctx, o, z, lb)
			}
			if !errors.Is(err, ErrPortBusy) {
				return nil, err
			}
			o.Notify(Event{Type: "port_busy", Message: fmt.Sprintf("port %d is busy; switching to device login", o.Port)})
		} else {
			o.Notify(Event{Type: "browser_unavailable", Message: "no browser (" + why + "); using device login"})
		}
	}
	return deviceLogin(ctx, o, z)
}

func browserLogin(ctx context.Context, o LoginOptions, z *Zoho, lb *Loopback) (*Token, error) {
	pk, err := NewPKCE()
	if err != nil {
		return nil, err
	}
	state, err := NewState()
	if err != nil {
		return nil, err
	}
	authURL := z.AuthURL(lb.RedirectURI(), state, o.Scopes, pk)
	o.Notify(Event{Type: "open_browser", Message: "Opening your browser to sign in to Zoho. If it does not open, visit the URL.", URL: authURL})
	if err := o.OpenBrowser(authURL); err != nil {
		o.Notify(Event{Type: "browser_unavailable", Message: "could not open a browser: " + err.Error() + "; open the URL manually", URL: authURL})
	}

	res, err := lb.Wait(ctx, o.Timeout)
	if err != nil {
		return nil, err
	}
	if res.Error != "" {
		return nil, &OAuthError{Code: res.Error, Description: "authorization was not granted"}
	}
	if subtle.ConstantTimeCompare([]byte(res.State), []byte(state)) != 1 {
		return nil, errors.New("OAuth state mismatch; possible CSRF, login aborted")
	}

	// Zoho tells us which data center the account lives in. Only trust
	// hosts we know, so a forged callback cannot redirect the code exchange.
	tokenDC := o.DC
	if o.AccountsURL == "" {
		if d, ok := dc.ByAccountsServer(res.AccountsServer); ok && res.AccountsServer != "" {
			tokenDC = d
		} else if d, ok := dc.ByLocation(res.Location); ok && res.Location != "" {
			tokenDC = d
		}
		z.AccountsURL = tokenDC.AccountsURL
	}

	t, err := z.Exchange(ctx, res.Code, lb.RedirectURI(), pk.Verifier)
	if err != nil {
		return nil, err
	}
	return finish(t, o, tokenDC, "browser"), nil
}

func deviceLogin(ctx context.Context, o LoginOptions, z *Zoho) (*Token, error) {
	code, err := z.StartDevice(ctx, o.Scopes)
	if err != nil {
		return nil, err
	}
	url, inURL := code.VerificationURIComplete, true
	msg := "Open the URL on any device and approve access. It should show code " + code.UserCode
	if url == "" {
		url, inURL = code.VerificationURL, false
		msg = "Open the URL on any device, enter the code and approve access. Code: " + code.UserCode
	}
	o.Notify(Event{
		Type:            "device_code",
		Message:         msg,
		URL:             url,
		UserCode:        code.UserCode,
		ExpiresInSecond: int(code.ExpiresIn().Seconds()),
		CodeInURL:       inURL,
	})
	resolve := func(loc string) (string, bool) {
		if o.AccountsURL != "" { // tests: stay on the mock server
			return o.AccountsURL, true
		}
		d, ok := dc.ByLocation(loc)
		return d.AccountsURL, ok
	}
	t, err := z.PollDevice(ctx, code, resolve, o.Sleep)
	if err != nil {
		return nil, err
	}
	tokenDC := o.DC
	if d, ok := dc.ByAccountsServer(z.AccountsURL); ok {
		tokenDC = d
	}
	return finish(t, o, tokenDC, "device"), nil
}

func finish(t *Token, o LoginOptions, d dc.DC, flow string) *Token {
	t.DC = d.Code
	t.Flow = flow
	if len(t.Scopes) == 0 {
		t.Scopes = append([]string(nil), o.Scopes...)
	}
	if t.AccountsServer == "" {
		t.AccountsServer = strings.TrimRight(d.AccountsURL, "/")
	}
	return t
}
