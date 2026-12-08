package cli

import (
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/Austinjayaraj/s247Cli/internal/output"
)

// Annotation keys read by "s247cli schema". Every runnable command sets
// annOutput; commands that call Site24x7 also set the API keys.
const (
	annScope     = "s247.scope"
	annVersion   = "s247.api_version"
	annEndpoints = "s247.endpoints" // newline-separated "METHOD /path"
	annOutput    = "s247.output"
	annNote      = "s247.note"
)

const (
	scopeReports = "Site24x7.Reports.Read"
	scopeAdmin   = "Site24x7.Admin.Read"
)

// apiDoc records a command's API use and output shape for "schema".
func apiDoc(cmd *cobra.Command, scope, version, out string, endpoints ...string) *cobra.Command {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[annOutput] = out
	if len(endpoints) > 0 {
		cmd.Annotations[annScope] = scope
		cmd.Annotations[annVersion] = version
		cmd.Annotations[annEndpoints] = strings.Join(endpoints, "\n")
	}
	return cmd
}

// note adds a free-text caveat to a command's schema entry.
func note(cmd *cobra.Command, text string) *cobra.Command {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[annNote] = text
	return cmd
}

type schemaDoc struct {
	Name        string            `json:"name" yaml:"name"`
	Version     string            `json:"version" yaml:"version"`
	ReadOnly    bool              `json:"read_only" yaml:"read_only"`
	Output      schemaContract    `json:"output" yaml:"output"`
	ExitCodes   map[string]string `json:"exit_codes" yaml:"exit_codes"`
	Env         map[string]string `json:"env" yaml:"env"`
	GlobalFlags []schemaFlag      `json:"global_flags" yaml:"global_flags"`
	Commands    []schemaCmd       `json:"commands" yaml:"commands"`
}

type schemaContract struct {
	Success string   `json:"success" yaml:"success"`
	Error   string   `json:"error" yaml:"error"`
	Formats []string `json:"formats" yaml:"formats"`
	Default string   `json:"default" yaml:"default"`
}

type schemaFlag struct {
	Name      string `json:"name" yaml:"name"`
	Shorthand string `json:"shorthand,omitempty" yaml:"shorthand,omitempty"`
	Type      string `json:"type" yaml:"type"`
	Default   string `json:"default,omitempty" yaml:"default,omitempty"`
	Usage     string `json:"usage" yaml:"usage"`
}

type schemaAPI struct {
	Endpoints []string `json:"endpoints" yaml:"endpoints"`
	Scope     string   `json:"scope" yaml:"scope"`
	Version   string   `json:"version" yaml:"version"`
}

type schemaCmd struct {
	Command  string       `json:"command" yaml:"command"`
	Usage    string       `json:"usage" yaml:"usage"`
	Summary  string       `json:"summary" yaml:"summary"`
	Aliases  []string     `json:"aliases,omitempty" yaml:"aliases,omitempty"`
	Flags    []schemaFlag `json:"flags,omitempty" yaml:"flags,omitempty"`
	API      *schemaAPI   `json:"api,omitempty" yaml:"api,omitempty"`
	Output   string       `json:"output" yaml:"output"`
	Note     string       `json:"note,omitempty" yaml:"note,omitempty"`
	Examples []string     `json:"examples,omitempty" yaml:"examples,omitempty"`
}

// exitCodes mirrors the constants in internal/output (a test keeps them in step).
var exitCodes = map[string]string{
	"0": "ok",
	"1": "API error or unexpected failure",
	"2": "usage: bad command, flag or argument",
	"3": "auth: not logged in, token expired or rejected, missing scope, or the plan has no API access",
	"4": "not found",
	"5": "rate limited or temporary Site24x7 failure; retry later",
}

// envDocs holds variable names and descriptions, no values.
var envDocs = map[string]string{ //nolint:gosec // G101: names, not credentials
	"S247_ACCESS_TOKEN":  "use this Zoho access token as-is: no login, no refresh (CI/headless); set S247_DC to match its data center",
	"S247_AGENT":         "1 forces agent mode (compact JSON), 0 forces human mode",
	"S247_CALLBACK_PORT": "loopback port for browser login (default 8765)",
	"S247_CLIENT_ID":     "Zoho OAuth client ID",
	"S247_CLIENT_SECRET": "OAuth client secret, only for confidential clients (device flow)",
	"S247_CONFIG_DIR":    "config directory (default: the OS user config dir)",
	"S247_DC":            "data center code, same as --dc",
	"S247_NO_BROWSER":    "skip the browser and use the device flow",
	"S247_OUTPUT":        "default output format, same as -o",
	"S247_PROFILE":       "profile name, same as --profile",
	"S247_TOKEN_STORE":   "file forces the credentials file instead of the OS keyring",
}

func newSchemaCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "schema [command...]",
		Short: "Describe every command as JSON: flags, API endpoint, scope, output shape",
		Long: `Print a machine-readable description of s247cli: every command with its
arguments, flags, the Site24x7 endpoint and OAuth scope it uses, and the shape
of its JSON output, plus exit codes and environment variables.

Give a command path (e.g. "schema reports availability") to describe only the
commands under it. Always JSON unless -o yaml is given. Needs no login.`,
		Example: `  s247cli schema
  s247cli schema monitors
  s247cli schema | jq '.data.commands[].command'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			root := cmd.Root()
			start := root
			if len(args) > 0 {
				c, rest, err := root.Find(args)
				if err != nil || len(rest) > 0 || c == root {
					return output.Errorf(output.ExitNotFound, "unknown_command", `run "s247cli schema" for the full list`, "no command %q", strings.Join(args, " "))
				}
				start = c
			}
			doc := buildSchema(root, start)
			r := a.renderer(cmd)
			if r.Format == output.Table {
				r.Format = output.JSON
			}
			return r.Write(doc, nil)
		},
	}
	return apiDoc(cmd, "", "", `{"data":{"name","version","read_only","output","exit_codes","env","global_flags","commands":[{"command","usage","summary","aliases","flags","api":{"endpoints","scope","version"},"output","note","examples"}]}}`)
}

func buildSchema(root, start *cobra.Command) schemaDoc {
	doc := schemaDoc{
		Name:     root.Name(),
		Version:  version,
		ReadOnly: true,
		Output: schemaContract{
			Success: `stdout: {"data":...,"meta":{"count","truncated"}} (meta only for lists)`,
			Error:   `stderr: {"error":{"code","message","hint"}}`,
			Formats: output.Formats,
			Default: "json when piped or run by an AI agent, table on a terminal",
		},
		ExitCodes:   exitCodes,
		Env:         envDocs,
		GlobalFlags: flagsOf(root.PersistentFlags()),
		Commands:    []schemaCmd{},
	}
	for _, c := range allCommands(start) {
		if !c.Runnable() || c.Hidden || c.Name() == "help" || isCompletion(c) {
			continue
		}
		doc.Commands = append(doc.Commands, describe(root, c))
	}
	sort.Slice(doc.Commands, func(i, j int) bool { return doc.Commands[i].Command < doc.Commands[j].Command })
	return doc
}

func isCompletion(c *cobra.Command) bool {
	for p := c; p != nil; p = p.Parent() {
		if p.Name() == "completion" {
			return true
		}
	}
	return false
}

func describe(root, c *cobra.Command) schemaCmd {
	path := strings.TrimSpace(strings.TrimPrefix(c.CommandPath(), root.Name()))
	sc := schemaCmd{
		Command: path,
		Usage:   c.UseLine(),
		Summary: c.Short,
		Aliases: c.Aliases,
		Flags:   flagsOf(c.LocalNonPersistentFlags()),
		Output:  c.Annotations[annOutput],
		Note:    c.Annotations[annNote],
	}
	if eps := c.Annotations[annEndpoints]; eps != "" {
		sc.API = &schemaAPI{
			Endpoints: strings.Split(eps, "\n"),
			Scope:     c.Annotations[annScope],
			Version:   c.Annotations[annVersion],
		}
	}
	for _, line := range strings.Split(c.Example, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			sc.Examples = append(sc.Examples, line)
		}
	}
	return sc
}

func flagsOf(fs *pflag.FlagSet) []schemaFlag {
	var out []schemaFlag
	fs.VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" || f.Name == "version" {
			return
		}
		sf := schemaFlag{Name: f.Name, Shorthand: f.Shorthand, Type: f.Value.Type(), Usage: f.Usage}
		if f.DefValue != "" && f.DefValue != "false" && f.DefValue != "[]" && f.DefValue != "0s" {
			sf.Default = f.DefValue
		}
		out = append(out, sf)
	})
	return out
}

// allCommands returns c and every command below it, depth first.
func allCommands(c *cobra.Command) []*cobra.Command {
	out := []*cobra.Command{c}
	for _, sub := range c.Commands() {
		out = append(out, allCommands(sub)...)
	}
	return out
}
