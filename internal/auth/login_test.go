package auth_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Austinjayaraj/s247Cli/internal/auth"
	"github.com/Austinjayaraj/s247Cli/internal/dc"
	"github.com/Austinjayaraj/s247Cli/internal/zohotest"
)

func noSleep(context.Context, time.Duration) error { return nil }

// fakeBrowser follows the authorize redirect to the loopback server, like a
// user clicking "Accept".
func fakeBrowser(t *testing.T) func(string) error {
	return func(u string) error {
		go func() {
			resp, err := http.Get(u)
			if err != nil {
				t.Errorf("fake browser: %v", err)
				return
			}
			resp.Body.Close()
		}()
		return nil
	}
}

func freePort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return p
}

type events struct {
	mu  sync.Mutex
	got []auth.Event
}

func (e *events) add(ev auth.Event) { e.mu.Lock(); e.got = append(e.got, ev); e.mu.Unlock() }
func (e *events) types() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var s []string
	for _, ev := range e.got {
		s = append(s, ev.Type)
	}
	return strings.Join(s, ",")
}

func baseOpts(srv *zohotest.Server, ev *events) auth.LoginOptions {
	d, _ := dc.ByCode("us")
	return auth.LoginOptions{
		DC: d, ClientID: srv.ClientID, AccountsURL: srv.URL, Timeout: 10 * time.Second,
		Sleep: noSleep, Notify: ev.add,
		BrowserAvailable: func() (bool, string) { return true, "" },
	}
}

func TestLoginBrowserPKCE(t *testing.T) {
	srv := zohotest.New("cid")
	defer srv.Close()
	ev := &events{}
	o := baseOpts(srv, ev)
	o.Port = freePort(t)
	o.OpenBrowser = fakeBrowser(t)

	tok, err := auth.Login(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if !srv.ValidAccess(tok.AccessToken) || tok.RefreshToken == "" || tok.Flow != "browser" {
		t.Errorf("bad token: %+v", tok)
	}
	if len(tok.Scopes) != len(auth.DefaultScopes) {
		t.Errorf("scopes %v", tok.Scopes)
	}
	form := srv.LastForms["token:authorization_code"]
	if form.Get("code_verifier") == "" || form.Get("client_secret") != "" {
		t.Errorf("expected PKCE verifier and no secret, got %v", form)
	}
	q := srv.LastForms["authorize"]
	for _, k := range []string{"code_challenge", "state"} {
		if q.Get(k) == "" {
			t.Errorf("authorize missing %s", k)
		}
	}
	if q.Get("access_type") != "offline" || q.Get("code_challenge_method") != "S256" {
		t.Errorf("authorize params %v", q)
	}
	if ev.types() != "open_browser" {
		t.Errorf("events %s", ev.types())
	}
}

func TestLoginBrowserSendsSecretWhenConfigured(t *testing.T) {
	srv := zohotest.New("cid")
	srv.ClientSecret = "shh"
	defer srv.Close()
	o := baseOpts(srv, &events{})
	o.ClientSecret = "shh"
	o.Port = freePort(t)
	o.OpenBrowser = fakeBrowser(t)
	if _, err := auth.Login(context.Background(), o); err != nil {
		t.Fatal(err)
	}
}

func TestLoginStateMismatchRejected(t *testing.T) {
	srv := zohotest.New("cid")
	defer srv.Close()
	o := baseOpts(srv, &events{})
	o.Port = freePort(t)
	o.OpenBrowser = func(u string) error {
		go func() {
			// Attacker-style callback with a forged state.
			resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(o.Port) + "/callback?code=x&state=forged")
			if err == nil {
				resp.Body.Close()
			}
		}()
		return nil
	}
	_, err := auth.Login(context.Background(), o)
	if err == nil || !strings.Contains(err.Error(), "state mismatch") {
		t.Fatalf("want state mismatch, got %v", err)
	}
}

func TestLoginPortBusyFallsBackToDevice(t *testing.T) {
	srv := zohotest.New("cid")
	srv.DeviceScript = []string{"authorization_pending", "ok"}
	defer srv.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ev := &events{}
	o := baseOpts(srv, ev)
	o.Port = ln.Addr().(*net.TCPAddr).Port
	o.OpenBrowser = func(string) error { t.Error("browser must not open"); return nil }

	tok, err := auth.Login(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if tok.Flow != "device" || ev.types() != "port_busy,device_code" {
		t.Errorf("flow=%s events=%s", tok.Flow, ev.types())
	}
}

func TestLoginNoBrowserUsesDevice(t *testing.T) {
	srv := zohotest.New("cid")
	defer srv.Close()
	ev := &events{}
	o := baseOpts(srv, ev)
	o.BrowserAvailable = func() (bool, string) { return false, "running over SSH" }
	tok, err := auth.Login(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if tok.Flow != "device" || ev.types() != "browser_unavailable,device_code" {
		t.Errorf("flow=%s events=%s", tok.Flow, ev.types())
	}
	if ev.got[1].UserCode != "ABCD-1234" || !strings.Contains(ev.got[1].URL, "ABCD-1234") {
		t.Errorf("device event %+v", ev.got[1])
	}
}

func TestDeviceFlowSlowDownAndOtherDC(t *testing.T) {
	srv := zohotest.New("cid")
	srv.DeviceScript = []string{"authorization_pending", "slow_down", "other_dc:in", "ok"}
	defer srv.Close()
	var slept []time.Duration
	o := baseOpts(srv, &events{})
	o.ForceDevice = true
	o.Sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	tok, err := auth.Login(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if srv.Calls["device_token"] != 4 {
		t.Errorf("polls=%d", srv.Calls["device_token"])
	}
	// 5s interval, +5s after slow_down.
	if len(slept) != 4 || slept[0] != 5*time.Second || slept[2] != 10*time.Second {
		t.Errorf("sleeps %v", slept)
	}
	if tok.Flow != "device" {
		t.Errorf("flow %s", tok.Flow)
	}
}

func TestDeviceFlowDenied(t *testing.T) {
	srv := zohotest.New("cid")
	srv.DeviceScript = []string{"access_denied"}
	defer srv.Close()
	o := baseOpts(srv, &events{})
	o.ForceDevice = true
	_, err := auth.Login(context.Background(), o)
	var oe *auth.OAuthError
	if !errors.As(err, &oe) || oe.Code != "access_denied" {
		t.Fatalf("got %v", err)
	}
}

func TestLoginRequiresClientID(t *testing.T) {
	_, err := auth.Login(context.Background(), auth.LoginOptions{})
	if !errors.Is(err, auth.ErrNoClientID) {
		t.Fatalf("got %v", err)
	}
}

func TestRefreshAndRevoke(t *testing.T) {
	srv := zohotest.New("cid")
	defer srv.Close()
	o := baseOpts(srv, &events{})
	o.ForceDevice = true
	tok, err := auth.Login(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	z := &auth.Zoho{AccountsURL: srv.URL, ClientID: "cid"}
	nt, err := z.Refresh(context.Background(), tok)
	if err != nil {
		t.Fatal(err)
	}
	if nt.AccessToken == tok.AccessToken || nt.RefreshToken != tok.RefreshToken || nt.Flow != "device" {
		t.Errorf("refresh: %+v", nt)
	}
	if err := z.Revoke(context.Background(), tok.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, err := z.Refresh(context.Background(), tok); err == nil {
		t.Error("refresh after revoke must fail")
	}
}

func TestBasicAuthEmptySecret(t *testing.T) {
	// base64("cid:") — Zoho's documented form for client-based apps.
	if got := auth.BasicAuth("cid", ""); got != "Basic Y2lkOg==" {
		t.Errorf("BasicAuth = %q", got)
	}
}

func TestRevokeRejectsWrongClient(t *testing.T) {
	srv := zohotest.New("cid")
	defer srv.Close()
	o := baseOpts(srv, &events{})
	o.ForceDevice = true
	tok, err := auth.Login(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	// Wrong client ID in the Basic header must not revoke the token.
	bad := &auth.Zoho{AccountsURL: srv.URL, ClientID: "other"}
	var oe *auth.OAuthError
	if err := bad.Revoke(context.Background(), tok.RefreshToken); !errors.As(err, &oe) || oe.Code != "invalid_request" {
		t.Fatalf("want invalid_request, got %v", err)
	}
	if len(srv.Revoked) != 0 {
		t.Fatalf("revoked with wrong client: %v", srv.Revoked)
	}
}
