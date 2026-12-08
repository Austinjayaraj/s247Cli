// Package cli builds the s247cli command tree. Commands are created by
// factories (no package-level command state) so tests can run them in-process.
package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Austinjayaraj/s247Cli/internal/api"
	"github.com/Austinjayaraj/s247Cli/internal/auth"
	"github.com/Austinjayaraj/s247Cli/internal/config"
	"github.com/Austinjayaraj/s247Cli/internal/dc"
	"github.com/Austinjayaraj/s247Cli/internal/output"
)

// Build info, stamped by GoReleaser via -ldflags.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// Deps are the outside-world hooks. Zero values use the real thing.
type Deps struct {
	Stdout, Stderr io.Writer
	Env            func(string) string
	IsTTY          func() bool
	Store          auth.Store
	HTTP           *http.Client
	Now            func() time.Time
	OpenBrowser    func(string) error
	GOOS           string
	// Overrides used by tests to point at mock servers.
	AccountsURL string
	APIURL      string
	Sleep       func(context.Context, time.Duration) error
}

func (d *Deps) fill() {
	if d.Stdout == nil {
		d.Stdout = os.Stdout
	}
	if d.Stderr == nil {
		d.Stderr = os.Stderr
	}
	if d.Env == nil {
		d.Env = os.Getenv
	}
	if d.IsTTY == nil {
		d.IsTTY = func() bool { return term.IsTerminal(int(os.Stdout.Fd())) }
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.OpenBrowser == nil {
		d.OpenBrowser = auth.OpenBrowser
	}
	if d.GOOS == "" {
		d.GOOS = runtime.GOOS
	}
}

// app holds per-invocation state shared by commands.
type app struct {
	deps     *Deps
	flags    globalFlags
	settings config.Settings
	render   *output.Renderer
	agent    string
}

type globalFlags struct {
	output  string
	profile string
	dc      string
	pretty  bool
}

// NewRootCmd builds the full command tree.
func NewRootCmd(deps *Deps) *cobra.Command {
	root, _ := newRoot(deps)
	return root
}

func newRoot(deps *Deps) (*cobra.Command, *app) {
	if deps == nil {
		deps = &Deps{}
	}
	deps.fill()
	a := &app{deps: deps}

	root := &cobra.Command{
		Use:   "s247cli",
		Short: "Site24x7 from the command line, for AI agents and people",
		Long: `s247cli reads Site24x7 monitoring data: current status, monitors, reports,
dashboards and logs. It is read-only.

Output: compact JSON on stdout when piped or run by an AI agent, a table in an
interactive terminal. Force a format with -o json|yaml|table. JSON is indented
on a terminal (unless an agent is detected); --pretty forces indentation.
Success is one JSON document: {"data":...,"meta":{...}}.
Errors go to stderr as {"error":{"code","message","hint"}}.

Exit codes: 0 ok, 1 API error, 2 usage, 3 auth, 4 not found, 5 rate limited.

Start with:  s247cli auth login
Agents: run "s247cli schema" for every command, flag and output shape.`,
		Example: `  s247cli auth login --dc in
  s247cli auth status
  s247cli auth status -o json`,
		Version:       fmt.Sprintf("%s (commit %s, built %s)", version, commit, date),
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			return a.init(cmd)
		},
	}
	root.SetOut(deps.Stdout)
	root.SetErr(deps.Stderr)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return output.Usage("%s", err.Error()) })

	pf := root.PersistentFlags()
	pf.StringVarP(&a.flags.output, "output", "o", "", "output format: json, yaml, table (default: json when piped or run by an agent, else table)")
	pf.StringVar(&a.flags.profile, "profile", "", "named profile from the config file (env S247_PROFILE)")
	pf.BoolVar(&a.flags.pretty, "pretty", false, "indent JSON by 2 spaces (default: indented on a terminal, compact when piped or run by an agent)")
	pf.StringVar(&a.flags.dc, "dc", "", "data center: "+strings.Join(dc.Codes(), ", ")+" (env S247_DC)")

	root.AddCommand(newAuthCmd(a), newCurrentStatusCmd(a), newMonitorsCmd(a), newReportsCmd(a), newLogsCmd(a), newDashboardsCmd(a), newAPICmd(a), newSchemaCmd(a), newVersionCmd(a))
	return root, a
}

func (a *app) init(cmd *cobra.Command) error {
	a.agent = output.DetectAgent(a.deps.Env)
	format, err := output.Resolve(a.flags.output, a.deps.Env, a.deps.IsTTY(), a.agent)
	a.render = &output.Renderer{Format: output.JSON, Out: cmd.OutOrStdout(), Err: cmd.ErrOrStderr(), Agent: a.agent,
		Pretty: output.PrettyJSON(a.flags.pretty, a.deps.IsTTY(), a.agent)}
	if err != nil {
		return err
	}
	a.render.Format = format
	if a.flags.dc != "" {
		if _, err := dc.ByCode(a.flags.dc); err != nil {
			return output.Usage("%s", err.Error())
		}
	}
	s, err := config.Load(a.deps.Env, a.flags.profile, a.flags.dc)
	if err != nil {
		return output.Errorf(output.ExitUsage, "config_error", "check the config file", "%s", err.Error())
	}
	a.settings = s
	if a.deps.Store == nil {
		a.deps.Store = auth.DefaultStore(s.ConfigDir, a.deps.Env)
	}
	return nil
}

// renderer returns the renderer, building a fallback if init never ran
// (e.g. flag parse errors).
func (a *app) renderer(cmd *cobra.Command) *output.Renderer {
	if a.render != nil {
		return a.render
	}
	agent := output.DetectAgent(a.deps.Env)
	f, err := output.Resolve(a.flags.output, a.deps.Env, a.deps.IsTTY(), agent)
	if err != nil {
		f = output.JSON
	}
	return &output.Renderer{Format: f, Out: cmd.OutOrStdout(), Err: cmd.ErrOrStderr(), Agent: agent,
		Pretty: output.PrettyJSON(a.flags.pretty, a.deps.IsTTY(), agent)}
}

func (a *app) manager() *auth.Manager {
	return &auth.Manager{
		Store:        a.deps.Store,
		Profile:      a.settings.Profile,
		ClientSecret: a.settings.ClientSecret,
		HTTP:         a.deps.HTTP,
		Now:          a.deps.Now,
		EnvToken:     a.settings.AccessToken,
		EnvDC:        a.settings.DC,
		AccountsURL:  a.deps.AccountsURL,
	}
}

// apiClient returns a Site24x7 client for the logged-in data center.
func (a *app) apiClient(t *auth.Token) (*api.Client, error) {
	base := a.deps.APIURL
	if base == "" {
		code := t.DC
		if code == "" {
			code = a.settings.DC
		}
		if code == "" {
			code = dc.Default
		}
		d, err := dc.ByCode(code)
		if err != nil {
			return nil, err
		}
		base = d.APIURL
	}
	m := a.manager()
	ua := "s247cli/" + version
	if a.agent != "" {
		ua += " agent/" + a.agent
	}
	return &api.Client{
		BaseURL:   base,
		HTTP:      a.deps.HTTP,
		UserAgent: ua,
		Token: func(ctx context.Context, force bool) (string, error) {
			tok, err := m.Token(ctx, force)
			if err != nil {
				return "", authError(err)
			}
			return tok.AccessToken, nil
		},
	}, nil
}

// Execute runs the CLI and returns the process exit code. Errors are
// rendered once, here.
func Execute(ctx context.Context, deps *Deps, args []string) int {
	root, a := newRoot(deps)
	root.SetArgs(args)
	cmd, err := root.ExecuteContextC(ctx)
	if err == nil {
		return output.ExitOK
	}
	e := output.AsError(mapErr(err))
	a.renderer(cmd).WriteError(e)
	return e.Exit
}

// mapErr turns cobra's untyped usage errors into typed ones.
func mapErr(err error) error {
	msg := err.Error()
	for _, p := range []string{"unknown command", "unknown flag", "unknown shorthand", "accepts ", "requires at least", "invalid argument", "flag needs an argument"} {
		if strings.Contains(msg, p) {
			return output.Usage("%s", msg)
		}
	}
	return err
}
