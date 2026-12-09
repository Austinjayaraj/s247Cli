package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Austinjayaraj/s247Cli/internal/api"
	"github.com/Austinjayaraj/s247Cli/internal/auth"
	"github.com/Austinjayaraj/s247Cli/internal/dc"
	"github.com/Austinjayaraj/s247Cli/internal/output"
)

func newAuthCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Log in to Site24x7 (Zoho OAuth) and manage the stored token",
		Long: `Log in with your Zoho account in the browser (OAuth 2.0 + PKCE).
When no browser is available (SSH, headless, or the callback port is busy)
login switches to the device flow: open the printed URL on any device and
enter the code.

Tokens are stored in the OS keyring (Windows Credential Manager, macOS
Keychain, Linux Secret Service), or in <config dir>/s247cli/credentials.json
(mode 0600) when no keyring exists. Set S247_TOKEN_STORE=file to force the file.

Scopes requested (read-only): ` + strings.Join(auth.DefaultScopes, ", ") + `

Environment:
  S247_CLIENT_ID       OAuth client ID (overrides config and the built-in default)
  S247_CLIENT_SECRET   OAuth client secret, only for confidential clients
  S247_ACCESS_TOKEN    use this access token as-is (no login, no refresh)
  S247_DC              data center, e.g. in, eu, us
  S247_CALLBACK_PORT   loopback port for the browser flow (default 8765)
  S247_NO_BROWSER      set to skip the browser and use the device flow`,
	}
	cmd.AddCommand(newLoginCmd(a), newStatusCmd(a), newRefreshCmd(a), newLogoutCmd(a))
	return cmd
}

func newLoginCmd(a *app) *cobra.Command {
	var (
		device, noBrowser bool
		clientID, scopes  string
		port              int
		timeout           time.Duration
	)
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Log in with your Zoho account (browser, or device code when no browser)",
		Long: `Log in with your Zoho account.

Browser flow: opens Zoho's consent page and receives the result on
http://127.0.0.1:<port>/callback (default port 8765; it must match the
redirect URI registered for the OAuth client). Falls back to the device flow
when no browser is available or the port is busy.

Device flow: prints a URL and a code on stderr. Agents receive it as one JSON
line: {"event":"device_code","url":...,"user_code":...}. Relay it to the user;
login waits until they approve (up to the code's expiry).

On success prints {"data":{"logged_in":true,...}} to stdout.`,
		Example: `  s247cli auth login
  s247cli auth login --dc in
  s247cli auth login --device
  S247_CLIENT_ID=1000.ABC s247cli auth login --port 8765`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			r := a.renderer(cmd)
			code := a.settings.DC
			if code == "" {
				code = dc.Default
			}
			d, err := dc.ByCode(code)
			if err != nil {
				return output.Usage("%s", err.Error())
			}
			cid := clientID
			if cid == "" {
				cid = a.settings.ClientID
			}
			if cid == "" {
				return output.Errorf(output.ExitAuth, "no_client_id",
					"set S247_CLIENT_ID or client_id in "+a.settings.ConfigPath+" (register a client at "+d.ConsoleURL+")",
					"no OAuth client ID configured")
			}
			p := port
			if p == 0 {
				p = a.settings.Port
			}
			var sc []string
			if scopes != "" {
				sc = auth.ParseScopes(scopes)
			}
			opts := auth.LoginOptions{
				DC: d, ClientID: cid, ClientSecret: a.settings.ClientSecret, Scopes: sc,
				Port: p, ForceDevice: device, NoBrowser: noBrowser, Timeout: timeout,
				HTTP: a.deps.HTTP, OpenBrowser: a.deps.OpenBrowser, Sleep: a.deps.Sleep,
				AccountsURL: a.deps.AccountsURL,
				BrowserAvailable: func() (bool, string) {
					return auth.BrowserAvailable(a.deps.GOOS, a.deps.Env)
				},
				Notify: func(e auth.Event) { r.Notice(e, humanEvent(e)) },
			}
			t, err := auth.Login(cmd.Context(), opts)
			if err != nil {
				return loginError(err)
			}
			t.ClientID = cid
			if err := a.deps.Store.Save(a.settings.Profile, t); err != nil {
				return fmt.Errorf("saving token: %w", err)
			}
			return r.Write(statusData(a, t, a.deps.Store.Name()), nil, statusColumns...)
		},
	}
	f := cmd.Flags()
	f.BoolVar(&device, "device", false, "use the device-code flow (no local browser needed)")
	f.BoolVar(&noBrowser, "no-browser", false, "do not open a browser; same as --device")
	f.StringVar(&clientID, "client-id", "", "OAuth client ID (env S247_CLIENT_ID)")
	f.IntVar(&port, "port", 0, "loopback callback port (default 8765, env S247_CALLBACK_PORT)")
	f.StringVar(&scopes, "scopes", "", "comma-separated scopes (default: read-only Site24x7 scopes)")
	f.DurationVar(&timeout, "timeout", 5*time.Minute, "how long to wait for the browser login")
	return apiDoc(cmd, "", "", `{"data":{"logged_in","profile","dc","api_base","flow","token_store","expires_at","expires_in_sec","expired","has_refresh_token","scopes"}}; device flow prints {"event":"device_code","url","user_code"} on stderr`)
}

var statusColumns = []string{"logged_in", "profile", "dc", "api_base", "flow", "token_store", "expires_at", "expires_in_sec", "expired", "has_refresh_token", "scopes"}

type statusOut struct {
	LoggedIn        bool     `json:"logged_in"`
	Profile         string   `json:"profile"`
	DC              string   `json:"dc"`
	APIBase         string   `json:"api_base"`
	AccountsServer  string   `json:"accounts_server,omitempty"`
	Flow            string   `json:"flow,omitempty"`
	TokenStore      string   `json:"token_store"`
	ExpiresAt       string   `json:"expires_at,omitempty"`
	ExpiresInSec    int64    `json:"expires_in_sec"`
	Expired         bool     `json:"expired"`
	HasRefreshToken bool     `json:"has_refresh_token"`
	Scopes          []string `json:"scopes"`
	Verified        *bool    `json:"verified,omitempty"`
}

// statusData describes a token without ever including the token itself.
func statusData(a *app, t *auth.Token, store string) statusOut {
	s := statusOut{
		LoggedIn: true, Profile: a.settings.Profile, DC: t.DC, AccountsServer: t.AccountsServer,
		Flow: t.Flow, TokenStore: store, HasRefreshToken: t.RefreshToken != "", Scopes: t.Scopes,
	}
	if s.Scopes == nil {
		s.Scopes = []string{}
	}
	if d, err := dc.ByCode(t.DC); err == nil {
		s.APIBase = d.APIURL
	}
	if !t.ExpiresAt.IsZero() {
		s.ExpiresAt = t.ExpiresAt.UTC().Format(time.RFC3339)
		left := t.ExpiresAt.Sub(a.deps.Now())
		s.ExpiresInSec = int64(left.Seconds())
		if left <= 0 {
			s.ExpiresInSec, s.Expired = 0, true
		}
	}
	return s
}

func newStatusCmd(a *app) *cobra.Command {
	var verify bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show login state: data center, scopes, expiry (never the token)",
		Long: `Show whether you are logged in, which data center and scopes the token
has, and when it expires. The token itself is never printed.

--verify also calls Site24x7 (GET /monitors/status/count) to prove the token
works. Exit code 3 when not logged in or the token is rejected.`,
		Example: `  s247cli auth status
  s247cli auth status --verify -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			m := a.manager()
			t, store, err := m.Current()
			if err != nil {
				return authError(err)
			}
			s := statusData(a, t, store)
			if verify {
				c, err := a.apiClient(t)
				if err != nil {
					return err
				}
				if _, err := c.Get(cmd.Context(), "/monitors/status/count", nil); err != nil {
					return apiError(err)
				}
				ok := true
				s.Verified = &ok
			}
			cols := statusColumns
			if verify {
				cols = append(append([]string{}, cols...), "verified")
			}
			return a.renderer(cmd).Write(s, nil, cols...)
		},
	}
	cmd.Flags().BoolVar(&verify, "verify", false, "call the API to check the token works")
	note(cmd, "calls Site24x7 only with --verify")
	return apiDoc(cmd, scopeReports, "2.0", `{"data":{"logged_in","profile","dc","api_base","flow","token_store","expires_at","expires_in_sec","expired","has_refresh_token","scopes"}}`, "GET /monitors/status/count")
}

func newRefreshCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "refresh",
		Short:   "Get a new access token now (normally automatic)",
		Long:    "Exchange the stored refresh token for a new access token. Commands do this automatically 60s before expiry and after a 401.",
		Example: "  s247cli auth refresh",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			m := a.manager()
			if m.EnvToken != "" {
				return output.Errorf(output.ExitUsage, "env_token", "unset S247_ACCESS_TOKEN to use the stored login", "S247_ACCESS_TOKEN is set; it cannot be refreshed")
			}
			t, err := m.Token(cmd.Context(), true)
			if err != nil {
				return authError(err)
			}
			return a.renderer(cmd).Write(statusData(a, t, a.deps.Store.Name()), nil, statusColumns...)
		},
	}
	return apiDoc(cmd, "", "", `{"data":{"logged_in","profile","dc","api_base","flow","token_store","expires_at","expires_in_sec","expired","has_refresh_token","scopes"}}`)
}

func newLogoutCmd(a *app) *cobra.Command {
	var keepRemote bool
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Revoke the refresh token at Zoho and delete it locally",
		Long: `Revoke the stored refresh token at Zoho (which also invalidates its access
tokens), then delete it from this machine. If revoking fails (offline), the
local copy is still deleted and "revoked": false is reported.`,
		Example: "  s247cli auth logout\n  s247cli auth logout --profile work",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			t, err := a.deps.Store.Load(a.settings.Profile)
			if errors.Is(err, auth.ErrNotLoggedIn) {
				return a.renderer(cmd).Write(map[string]any{"logged_out": true, "was_logged_in": false, "revoked": false}, nil, "logged_out", "was_logged_in", "revoked")
			}
			if err != nil {
				return err
			}
			revoked, revokeErr := false, ""
			if !keepRemote && t.RefreshToken != "" {
				accounts := t.AccountsServer
				if a.deps.AccountsURL != "" {
					accounts = a.deps.AccountsURL
				}
				z := &auth.Zoho{HTTP: a.deps.HTTP, AccountsURL: accounts, ClientID: t.ClientID, ClientSecret: a.settings.ClientSecret}
				ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
				defer cancel()
				if err := z.Revoke(ctx, t.RefreshToken); err != nil {
					revokeErr = err.Error()
				} else {
					revoked = true
				}
			}
			if err := a.deps.Store.Delete(a.settings.Profile); err != nil {
				return fmt.Errorf("deleting stored token: %w", err)
			}
			out := map[string]any{"logged_out": true, "was_logged_in": true, "revoked": revoked}
			if revokeErr != "" {
				out["revoke_error"] = revokeErr
			}
			return a.renderer(cmd).Write(out, nil, "logged_out", "was_logged_in", "revoked", "revoke_error")
		},
	}
	cmd.Flags().BoolVar(&keepRemote, "local-only", false, "only delete the local token; do not revoke at Zoho")
	return apiDoc(cmd, "", "", `{"data":{"logged_out","was_logged_in","revoked","revoke_error"}}`)
}

func newVersionCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "version",
		Short:   "Print version information",
		Example: "  s247cli version -o json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.renderer(cmd).Write(map[string]string{"version": version, "commit": commit, "date": date}, nil, "version", "commit", "date")
		},
	}
	return apiDoc(cmd, "", "", `{"data":{"version","commit","date"}}`)
}

func humanEvent(e auth.Event) string {
	switch e.Type {
	case "device_code":
		if e.CodeInURL {
			return fmt.Sprintf("To log in, open:\n  %s\nand approve. The page fills in the code; check it shows %s  (expires in %ds)\nWaiting for approval...", e.URL, e.UserCode, e.ExpiresInSecond)
		}
		return fmt.Sprintf("To log in, open:\n  %s\nand enter code: %s  (expires in %ds)\nWaiting for approval...", e.URL, e.UserCode, e.ExpiresInSecond)
	case "open_browser":
		return e.Message + "\n  " + e.URL
	default:
		if e.URL != "" {
			return e.Message + "\n  " + e.URL
		}
		return e.Message
	}
}

func authError(err error) error {
	if errors.Is(err, auth.ErrNotLoggedIn) {
		return output.Errorf(output.ExitAuth, "not_logged_in", "run: s247cli auth login", "not logged in")
	}
	var oe *auth.OAuthError
	if errors.As(err, &oe) {
		return &output.Error{Code: "auth_" + oe.Code, Message: oe.Error(), Hint: "run: s247cli auth login", Exit: output.ExitAuth, Err: err}
	}
	var e *output.Error
	if errors.As(err, &e) {
		return e
	}
	return &output.Error{Code: "auth_error", Message: err.Error(), Hint: "run: s247cli auth login", Exit: output.ExitAuth, Err: err}
}

func loginError(err error) error {
	if errors.Is(err, context.Canceled) {
		return output.Errorf(output.ExitAuth, "login_cancelled", "", "login cancelled")
	}
	return authError(err)
}

// apiError maps Site24x7 API errors to CLI errors and exit codes.
func apiError(err error) error {
	if api.IsTimeout(err) {
		return &output.Error{Code: "network_timeout", Message: err.Error(), Hint: "network timeout, retry", Exit: output.ExitRetry, Err: err}
	}
	var ae *api.Error
	if !errors.As(err, &ae) {
		return err
	}
	e := &output.Error{Code: "api_error", Message: ae.Message, Exit: output.ExitAPI, Err: err}
	switch {
	case strings.Contains(strings.ToLower(ae.Message), "not supported for this pack"):
		// Token is fine; the Site24x7 subscription has no API access.
		e.Code, e.Exit, e.Hint = "plan_no_api", output.ExitAuth, "the Site24x7 plan on this account does not include API access; use an account whose plan supports the API"
	case ae.HTTPStatus == 401 || ae.HTTPStatus == 403:
		e.Code, e.Exit, e.Hint = "auth_rejected", output.ExitAuth, "run: s247cli auth login (check the token has the needed scope)"
	case ae.HTTPStatus == 404:
		e.Code, e.Exit, e.Hint = "not_found", output.ExitNotFound, "check the ID: s247cli monitors list, s247cli monitors groups list"
	case ae.HTTPStatus == 429 || ae.HTTPStatus >= 500:
		e.Code, e.Exit, e.Hint = "temporary", output.ExitRetry, "retry later"
	}
	return e
}
