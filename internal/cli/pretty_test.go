package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestJSONIndentation: indented for a person at a terminal or with --pretty;
// compact when piped or when an agent is detected.
func TestJSONIndentation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		tty    bool
		env    map[string]string
		args   []string
		pretty bool
	}{
		{"terminal, -o json", true, nil, []string{"-o", "json"}, true},
		{"terminal, S247_OUTPUT=json", true, map[string]string{"S247_OUTPUT": "json"}, nil, true},
		{"piped", false, nil, nil, false},
		{"terminal, S247_AGENT=1", true, map[string]string{"S247_AGENT": "1"}, []string{"-o", "json"}, false},
		{"terminal, agent env var", true, map[string]string{"CLAUDECODE": "1"}, []string{"-o", "json"}, false},
		{"terminal, S247_AGENT=0 overrides agent var", true, map[string]string{"S247_AGENT": "0", "CLAUDECODE": "1"}, []string{"-o", "json"}, true},
		{"piped, --pretty", false, nil, []string{"--pretty"}, true},
		{"agent, --pretty", false, map[string]string{"S247_AGENT": "1"}, []string{"--pretty"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.tty = tc.tty
			for k, v := range tc.env {
				h.env[k] = v
			}
			if code := h.run(append([]string{"version"}, tc.args...)...); code != 0 {
				t.Fatalf("exit %d: %s", code, h.stderr.String())
			}
			out := h.stdout.String()
			if !json.Valid([]byte(out)) {
				t.Fatalf("not JSON: %q", out)
			}
			body := strings.TrimSuffix(out, "\n")
			indented := strings.Contains(body, "\n  \"data\": {\n    \"")
			compact := !strings.Contains(body, "\n") && !strings.Contains(body, " ")
			if tc.pretty && !indented {
				t.Errorf("want 2-space indented JSON, got %q", out)
			}
			if !tc.pretty && !compact {
				t.Errorf("want compact one-line JSON, got %q", out)
			}
		})
	}
}

// Errors on stderr stay one JSON line even with --pretty, so agents and
// scripts can parse them line by line.
func TestPrettyKeepsErrorsOneLine(t *testing.T) {
	h := newHarness(t)
	if code := h.run("monitors", "get", "1", "--pretty"); code != 3 {
		t.Fatalf("exit %d", code)
	}
	errOut := strings.TrimSuffix(h.stderr.String(), "\n")
	if strings.Contains(errOut, "\n") || !json.Valid([]byte(errOut)) {
		t.Errorf("error should be one JSON line: %q", h.stderr.String())
	}
}
