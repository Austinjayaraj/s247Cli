package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Austinjayaraj/s247Cli/internal/auth"
	"github.com/Austinjayaraj/s247Cli/internal/zohotest"
)

type harness struct {
	t      *testing.T
	zoho   *zohotest.Server
	api    *httptest.Server
	store  *auth.FileStore
	env    map[string]string
	stdout bytes.Buffer
	stderr bytes.Buffer
	tty    bool
	goos   string // "" = runtime.GOOS
	// routes maps an API path to a raw response body (fixture). Unrouted
	// paths answer with a small status-count body.
	routes map[string]string
	// reqs records API requests (path?query and Accept header).
	reqs []apiReq
	mu   sync.Mutex
}

func (h *harness) requests() []apiReq {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]apiReq(nil), h.reqs...)
}

type apiReq struct {
	Method string
	URL    string
	Accept string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, zoho: zohotest.New("test-client")}
	t.Cleanup(h.zoho.Close)
	h.api = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Zoho-oauthtoken ")
		if !h.zoho.ValidAccess(tok) {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"code":401,"message":"Unauthorized"}`))
			return
		}
		h.mu.Lock()
		h.reqs = append(h.reqs, apiReq{Method: r.Method, URL: r.URL.RequestURI(), Accept: r.Header.Get("Accept")})
		h.mu.Unlock()
		if body, ok := h.routes[r.URL.Path]; ok {
			if strings.HasPrefix(body, "HTTP ") { // "HTTP 404 {json}"
				code, _ := strconv.Atoi(body[5:8])
				w.WriteHeader(code)
				body = body[9:]
			}
			_, _ = w.Write([]byte(body))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"up":{"count":1}}}`))
	}))
	t.Cleanup(h.api.Close)
	dir := t.TempDir()
	h.store = &auth.FileStore{Path: filepath.Join(dir, "credentials.json")}
	h.env = map[string]string{"S247_CONFIG_DIR": dir, "S247_CLIENT_ID": "test-client", "S247_NO_BROWSER": "1"}
	return h
}

func (h *harness) run(args ...string) int {
	h.stdout.Reset()
	h.stderr.Reset()
	deps := &Deps{
		Stdout: &h.stdout, Stderr: &h.stderr,
		Env:   func(k string) string { return h.env[k] },
		IsTTY: func() bool { return h.tty },
		GOOS:  h.goos,
		Store: h.store, AccountsURL: h.zoho.URL, APIURL: h.api.URL,
		Sleep: func(context.Context, time.Duration) error { return nil },
		OpenBrowser: func(u string) error {
			go func() {
				r, err := http.Get(u)
				if err == nil {
					r.Body.Close()
				}
			}()
			return nil
		},
	}
	return Execute(context.Background(), deps, args)
}

func (h *harness) json() map[string]any {
	h.t.Helper()
	var m map[string]any
	if err := json.Unmarshal(h.stdout.Bytes(), &m); err != nil {
		h.t.Fatalf("stdout is not one JSON document: %v\n%s", err, h.stdout.String())
	}
	return m
}

func TestAuthLoginDeviceThenStatus(t *testing.T) {
	h := newHarness(t)
	h.env["S247_AGENT"] = "1"
	if code := h.run("auth", "login"); code != 0 {
		t.Fatalf("exit %d stderr=%s", code, h.stderr.String())
	}
	data := h.json()["data"].(map[string]any)
	if data["logged_in"] != true || data["flow"] != "device" || data["dc"] != "us" {
		t.Errorf("login data %v", data)
	}
	// Agent gets the device code as JSON lines on stderr.
	lines := strings.Split(strings.TrimSpace(h.stderr.String()), "\n")
	var ev map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &ev); err != nil || ev["event"] != "device_code" || ev["user_code"] != "ABCD-1234" || ev["code_in_url"] != true {
		t.Errorf("stderr events: %s", h.stderr.String())
	}

	if code := h.run("auth", "status", "--verify"); code != 0 {
		t.Fatalf("status exit %d: %s", code, h.stderr.String())
	}
	out := h.stdout.String()
	if strings.Contains(out, "access-") || strings.Contains(out, "refresh-") {
		t.Fatalf("status leaked a token: %s", out)
	}
	st := h.json()["data"].(map[string]any)
	if st["verified"] != true || st["has_refresh_token"] != true || st["token_store"] != "file" {
		t.Errorf("status %v", st)
	}
}

func TestAuthLoginBrowser(t *testing.T) {
	h := newHarness(t)
	delete(h.env, "S247_NO_BROWSER")
	// Pin the browser check: same result on every CI runner (a headless
	// Linux runner has no DISPLAY and would correctly pick the device flow).
	h.goos = "linux"
	h.env["DISPLAY"] = ":0"
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	if code := h.run("auth", "login", "--port", strconv.Itoa(port), "-o", "json"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	if d := h.json()["data"].(map[string]any); d["flow"] != "browser" {
		t.Errorf("flow %v", d["flow"])
	}
}

func TestAuthLoginHeadlessLinuxUsesDevice(t *testing.T) {
	h := newHarness(t)
	delete(h.env, "S247_NO_BROWSER")
	h.goos = "linux" // no DISPLAY / WAYLAND_DISPLAY in h.env
	if code := h.run("auth", "login", "-o", "json"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	if d := h.json()["data"].(map[string]any); d["flow"] != "device" {
		t.Errorf("flow %v", d["flow"])
	}
}

func TestAuthStatusNotLoggedIn(t *testing.T) {
	h := newHarness(t)
	code := h.run("auth", "status", "-o", "json")
	if code != 3 {
		t.Fatalf("exit %d", code)
	}
	if h.stdout.Len() != 0 {
		t.Errorf("stdout must be empty on error: %s", h.stdout.String())
	}
	var e map[string]map[string]string
	if err := json.Unmarshal(h.stderr.Bytes(), &e); err != nil || e["error"]["code"] != "not_logged_in" || e["error"]["hint"] == "" {
		t.Errorf("stderr %s", h.stderr.String())
	}
}

func TestAuthStatusTableForHumans(t *testing.T) {
	h := newHarness(t)
	h.run("auth", "login")
	h.tty = true
	if code := h.run("auth", "status"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.HasPrefix(h.stdout.String(), "logged_in") || !strings.Contains(h.stdout.String(), "Site24x7.Reports.Read") {
		t.Errorf("table output:\n%s", h.stdout.String())
	}
}

func TestAuthRefreshAndAutoRefreshOn401(t *testing.T) {
	h := newHarness(t)
	h.run("auth", "login")
	before, _ := h.store.Load("default")
	if code := h.run("auth", "refresh"); code != 0 {
		t.Fatalf("refresh exit %d: %s", code, h.stderr.String())
	}
	after, _ := h.store.Load("default")
	if after.AccessToken == before.AccessToken || after.RefreshToken != before.RefreshToken {
		t.Errorf("refresh did not rotate access token")
	}
	// Server forgets the access token: --verify must refresh once and succeed.
	h.zoho.ExpireAll()
	if code := h.run("auth", "status", "--verify"); code != 0 {
		t.Fatalf("verify after expiry exit %d: %s", code, h.stderr.String())
	}
	if h.zoho.Calls["token:refresh_token"] != 2 {
		t.Errorf("refresh calls %d", h.zoho.Calls["token:refresh_token"])
	}
}

func TestAuthLogoutRevokes(t *testing.T) {
	h := newHarness(t)
	h.run("auth", "login")
	tok, _ := h.store.Load("default")
	if code := h.run("auth", "logout"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	d := h.json()["data"].(map[string]any)
	if d["revoked"] != true || d["logged_out"] != true {
		t.Errorf("logout %v", d)
	}
	if len(h.zoho.Revoked) != 1 || h.zoho.Revoked[0] != tok.RefreshToken {
		t.Errorf("revoked %v", h.zoho.Revoked)
	}
	if _, err := h.store.Load("default"); err == nil {
		t.Error("token still stored")
	}
	if code := h.run("auth", "logout"); code != 0 || h.json()["data"].(map[string]any)["was_logged_in"] != false {
		t.Errorf("second logout: %d %s", code, h.stdout.String())
	}
}

func TestUsageErrors(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"unknown flag", []string{"auth", "status", "--bogus"}},
		{"bad dc", []string{"--dc", "mars", "auth", "status"}},
		{"bad output", []string{"-o", "xml", "auth", "status"}},
		{"extra arg", []string{"auth", "status", "extra"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			if code := h.run(c.args...); code != 2 {
				t.Errorf("exit %d stderr=%s", code, h.stderr.String())
			}
			if !strings.Contains(h.stderr.String(), `"code":"usage"`) {
				t.Errorf("stderr %s", h.stderr.String())
			}
		})
	}
}

func TestLoginWithoutClientID(t *testing.T) {
	h := newHarness(t)
	delete(h.env, "S247_CLIENT_ID")
	if code := h.run("auth", "login"); code != 3 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(h.stderr.String(), "no_client_id") {
		t.Errorf("stderr %s", h.stderr.String())
	}
}

func TestEnvAccessToken(t *testing.T) {
	h := newHarness(t)
	h.env["S247_ACCESS_TOKEN"] = "not-valid"
	h.env["S247_DC"] = "in"
	if code := h.run("auth", "status"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	d := h.json()["data"].(map[string]any)
	if d["token_store"] != "env" || d["dc"] != "in" {
		t.Errorf("%v", d)
	}
	if code := h.run("auth", "status", "--verify"); code != 3 {
		t.Errorf("rejected env token should exit 3, got %d: %s", code, h.stderr.String())
	}
}

func TestHelpHasExamples(t *testing.T) {
	root := NewRootCmd(&Deps{Env: func(string) string { return "" }})
	for _, c := range allCommands(root) {
		if c.Runnable() && c.Name() != "help" && c.Name() != "completion" && c.Parent() != nil && c.Parent().Name() != "completion" && c.Example == "" {
			t.Errorf("%s has no examples in --help", c.CommandPath())
		}
	}
}

func TestDeviceCodePromptWording(t *testing.T) {
	ev := auth.Event{Type: "device_code", URL: "https://accounts.example.com/x?devcode=QQ", UserCode: "ABCD-1234", ExpiresInSecond: 300, CodeInURL: true}
	if s := humanEvent(ev); strings.Contains(s, "enter code") || !strings.Contains(s, "ABCD-1234") {
		t.Errorf("prefilled URL should not ask to enter the code: %q", s)
	}
	ev.CodeInURL = false
	if s := humanEvent(ev); !strings.Contains(s, "enter code: ABCD-1234") {
		t.Errorf("plain URL should ask to enter the code: %q", s)
	}
}
