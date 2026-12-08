package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// TestAgentScenarios plays an AI agent with no prior knowledge of s247cli. It
// reads the schema, then answers typical questions using only commands and
// fields the schema describes, against the docs fixtures. It checks that
// output is valid and compact. scripts/agent-test.sh runs it.
func TestAgentScenarios(t *testing.T) {
	h := reportsHarness(t)
	h.routes["/dashboard_views"] = docFixture(t, "dashboard_views.json")

	// Step 1: discover.
	doc := schemaOf(t, h)
	cmds := map[string]schemaCmd{}
	for _, c := range doc.Commands {
		cmds[c.Command] = c
	}
	use := func(question, command string, args ...string) map[string]any {
		t.Helper()
		sc, ok := cmds[command]
		if !ok {
			t.Fatalf("%s: schema has no %q", question, command)
		}
		for _, a := range args {
			if strings.HasPrefix(a, "--") && !hasFlag(sc, strings.TrimPrefix(a, "--")) {
				t.Fatalf("%s: schema for %q has no flag %s", question, command, a)
			}
		}
		full := append(strings.Fields(command), args...)
		if code := h.run(full...); code != 0 {
			t.Fatalf("%s: %v exit %d: %s", question, full, code, h.stderr.String())
		}
		out := h.stdout.Bytes()
		compactCheck(t, question, out)
		var m map[string]any
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatalf("%s: not JSON: %v", question, err)
		}
		return m
	}

	// "Which monitors are down?"
	st := use("which monitors are down", "status", "--status", "down")
	var down []string
	for _, m := range st["data"].(map[string]any)["monitors"].([]any) {
		down = append(down, m.(map[string]any)["name"].(string))
	}
	if strings.Join(down, ",") != "Zylker Server" {
		t.Errorf("down monitors %v", down)
	}

	// "What is the ID of the monitor called ...?"
	ml := use("find monitor by name", "monitors list", "--name", "dns")
	if l := ml["data"].([]any); len(l) == 0 || l[0].(map[string]any)["id"] == "" {
		t.Errorf("monitor search %v", ml)
	}

	// "Availability of monitor X over the last 7 days?"
	av := use("availability last 7 days", "reports availability", "113770000025720011", "--period", "7d")
	sum := av["data"].(map[string]any)["summary"].(map[string]any)
	if _, ok := sum["availability_pct"].(float64); !ok {
		t.Errorf("availability_pct missing or not a number: %v", sum)
	}
	if h.requests()[len(h.requests())-1].URL != "/availability/monitor/113770000025720011?period=2" {
		t.Errorf("7d should map to period=2: %v", h.requests()[len(h.requests())-1].URL)
	}

	// "Any alarms in the last 24 hours?"
	al := use("alarms last 24h", "reports alarms")
	if _, ok := al["meta"].(map[string]any)["count"]; !ok {
		t.Errorf("alarms meta %v", al["meta"])
	}

	// "Which dashboards do we have?"
	ds := use("dashboards", "dashboards list")
	if len(ds["data"].([]any)) != 2 {
		t.Errorf("dashboards %v", ds)
	}

	// A mistake gets a usable error, not a crash.
	if code := h.run("reports", "availability", "not-an-id"); code != 2 {
		t.Errorf("bad id exit %d", code)
	}
	var e struct {
		Error struct{ Code, Message, Hint string } `json:"error"`
	}
	if err := json.Unmarshal(h.stderr.Bytes(), &e); err != nil || e.Error.Code == "" || e.Error.Message == "" {
		t.Errorf("error is not structured JSON: %s", h.stderr.String())
	}
}

func hasFlag(sc schemaCmd, name string) bool {
	for _, f := range sc.Flags {
		if f.Name == name {
			return true
		}
	}
	return false
}

// compactCheck: one line, no indentation, and a size budget for fixture data.
func compactCheck(t *testing.T, label string, out []byte) {
	t.Helper()
	out = bytes.TrimRight(out, "\n")
	if bytes.Contains(out, []byte("\n")) || bytes.Contains(out, []byte(`": `)) {
		t.Errorf("%s: output is not compact JSON", label)
	}
	if len(out) > 4096 {
		t.Errorf("%s: %d bytes, over the 4 KiB budget for fixture answers", label, len(out))
	}
}
