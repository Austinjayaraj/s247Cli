// Package output renders command results: compact JSON for agents and
// pipes, tables for people. Data goes to stdout; diagnostics go to stderr.
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"

	"gopkg.in/yaml.v3"
)

// Formats.
const (
	JSON  = "json"
	YAML  = "yaml"
	Table = "table"
)

// Formats lists the valid -o values.
var Formats = []string{JSON, YAML, Table}

// Resolve picks the output format: explicit flag, then S247_OUTPUT, then
// JSON for agents and pipes, table for an interactive terminal.
func Resolve(flag string, env func(string) string, isTTY bool, agent string) (string, error) {
	f := strings.ToLower(strings.TrimSpace(flag))
	if f == "" {
		f = strings.ToLower(env("S247_OUTPUT"))
	}
	switch f {
	case JSON, YAML, Table:
		return f, nil
	case "":
	default:
		return "", Usage("unknown output format %q (valid: %s)", f, strings.Join(Formats, ", "))
	}
	if agent != "" || !isTTY {
		return JSON, nil
	}
	return Table, nil
}

// Meta accompanies list results.
type Meta struct {
	Count     int  `json:"count" yaml:"count"`
	Truncated bool `json:"truncated" yaml:"truncated"`
	// Total is how many there were before the limit; set only when truncated.
	Total int `json:"total,omitempty" yaml:"total,omitempty"`
	// Hint replaces the footer's "use --limit 0 for all" advice (tables only).
	Hint string `json:"-" yaml:"-"`
}

// footer is the line printed under a truncated table.
func (m *Meta) footer() string {
	if m == nil || !m.Truncated {
		return ""
	}
	hint := m.Hint
	if hint == "" {
		hint = "use --limit 0 for all"
	}
	if m.Total > m.Count {
		return fmt.Sprintf("showing %d of %d, %s", m.Count, m.Total, hint)
	}
	return fmt.Sprintf("showing %d, more available; %s", m.Count, hint)
}

// Envelope is the single JSON document written to stdout on success.
type Envelope struct {
	Data any   `json:"data" yaml:"data"`
	Meta *Meta `json:"meta,omitempty" yaml:"meta,omitempty"`
}

// Renderer writes results in one format.
type Renderer struct {
	Format string
	Out    io.Writer
	Err    io.Writer
	Agent  string // detected agent, "" for humans
	// Pretty indents JSON on stdout by 2 spaces. Errors and notices on
	// stderr stay one line.
	Pretty bool
}

// PrettyJSON reports whether stdout JSON should be indented: forced by
// --pretty, otherwise only for a person at a terminal (never for an agent
// or a pipe).
func PrettyJSON(flag, isTTY bool, agent string) bool {
	return flag || (isTTY && agent == "")
}

// Write renders data. Columns (optional) fix table column order.
func (r *Renderer) Write(data any, meta *Meta, columns ...string) error {
	switch r.Format {
	case YAML:
		enc := yaml.NewEncoder(r.Out)
		enc.SetIndent(2)
		if err := enc.Encode(toPlain(Envelope{Data: data, Meta: meta})); err != nil {
			return err
		}
		return enc.Close()
	case Table:
		if err := writeTable(r.Out, toPlain(data), columns); err != nil {
			return err
		}
		if f := meta.footer(); f != "" {
			_, err := fmt.Fprintf(r.Out, "\n%s\n", f)
			return err
		}
		return nil
	default:
		var b []byte
		var err error
		if r.Pretty {
			b, err = json.MarshalIndent(Envelope{Data: data, Meta: meta}, "", "  ")
		} else {
			b, err = json.Marshal(Envelope{Data: data, Meta: meta})
		}
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(r.Out, "%s\n", b)
		return err
	}
}

// WriteError renders an error on stderr: JSON for agents/non-table formats,
// plain text otherwise.
func (r *Renderer) WriteError(e *Error) {
	if r.Format != Table || r.Agent != "" {
		b, _ := json.Marshal(map[string]*Error{"error": e})
		fmt.Fprintf(r.Err, "%s\n", b)
		return
	}
	fmt.Fprintf(r.Err, "Error: %s\n", e.Message)
	if e.Hint != "" {
		fmt.Fprintf(r.Err, "Hint: %s\n", e.Hint)
	}
}

// Notice writes a progress message to stderr. Agents get one JSON line.
func (r *Renderer) Notice(v any, human string) {
	if r.Agent != "" || r.Format != Table {
		b, _ := json.Marshal(v)
		fmt.Fprintf(r.Err, "%s\n", b)
		return
	}
	fmt.Fprintln(r.Err, human)
}

// toPlain round-trips through JSON so structs become maps with JSON names.
func toPlain(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return v
	}
	return out
}

func writeTable(w io.Writer, data any, columns []string) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	switch v := data.(type) {
	case []any:
		rows := make([]map[string]any, 0, len(v))
		for _, it := range v {
			if m, ok := it.(map[string]any); ok {
				rows = append(rows, m)
			}
		}
		if len(rows) == 0 {
			fmt.Fprintln(tw, "(no results)")
			return tw.Flush()
		}
		cols := columns
		if len(cols) == 0 {
			cols = sortedKeys(rows[0])
		}
		fmt.Fprintln(tw, strings.ToUpper(strings.Join(cols, "\t")))
		for _, row := range rows {
			cells := make([]string, len(cols))
			for i, c := range cols {
				cells[i] = cell(row[c])
			}
			fmt.Fprintln(tw, strings.Join(cells, "\t"))
		}
	case map[string]any:
		keys := columns
		if len(keys) == 0 {
			keys = sortedKeys(v)
		}
		for _, k := range keys {
			if val, ok := v[k]; ok {
				fmt.Fprintf(tw, "%s\t%s\n", k, cell(val))
			}
		}
	default:
		fmt.Fprintln(tw, cell(v))
	}
	return tw.Flush()
}

func sortedKeys(m map[string]any) []string {
	k := make([]string, 0, len(m))
	for key := range m {
		k = append(k, key)
	}
	sort.Strings(k)
	return k
}

func cell(v any) string {
	switch x := v.(type) {
	case nil:
		return "-"
	case string:
		return x
	case []any:
		parts := make([]string, len(x))
		for i, p := range x {
			parts[i] = cell(p)
		}
		return strings.Join(parts, ",")
	case map[string]any:
		b, _ := json.Marshal(x)
		return string(b)
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprintf("%d", int64(x))
		}
		return fmt.Sprintf("%g", x)
	default:
		return fmt.Sprint(x)
	}
}
