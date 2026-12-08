package cli

// Live tests call the real Site24x7 API with the stored login. They are
// read-only and skipped unless S247_LIVE_TEST=1. Run:
//
//	S247_LIVE_TEST=1 go test ./internal/cli -run Live -v
//
// With S247_RECORD=1 they also save scrubbed API responses to
// testdata/fixtures/recorded/ for a human to review before committing.

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Austinjayaraj/s247Cli/internal/auth"
	"github.com/Austinjayaraj/s247Cli/internal/config"
	"github.com/Austinjayaraj/s247Cli/internal/scrub"
)

const recordedDir = "../../testdata/fixtures/recorded"

func liveRun(t *testing.T, args ...string) (int, map[string]any, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Execute(context.Background(), &Deps{Stdout: &out, Stderr: &errb, IsTTY: func() bool { return false }}, append(args, "-o", "json"))
	var doc map[string]any
	if code == 0 {
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatalf("%v: stdout is not one JSON document: %v\n%s", args, err, out.String())
		}
		if _, ok := doc["data"]; !ok {
			t.Fatalf("%v: no data key: %s", args, out.String())
		}
	}
	return code, doc, errb.String()
}

func TestLiveReadOnly(t *testing.T) {
	if os.Getenv("S247_LIVE_TEST") != "1" {
		t.Skip("set S247_LIVE_TEST=1 to call the real Site24x7 API")
	}
	code, doc, stderr := liveRun(t, "auth", "status", "--verify")
	if code != 0 {
		t.Fatalf("auth status --verify: exit %d %s (log in first)", code, stderr)
	}
	if strings.Contains(stderr+toJSON(doc), "1000.") {
		t.Fatal("output contains something token-shaped")
	}

	for _, args := range [][]string{{"status"}, {"status", "--all"}, {"monitors", "list"}, {"monitors", "groups", "list"}, {"dashboards", "list"}, {"schema"}} {
		if code, _, stderr := liveRun(t, args...); code != 0 {
			t.Errorf("%v: exit %d %s", args, code, stderr)
		}
	}

	_, doc, _ = liveRun(t, "monitors", "list", "--limit", "1")
	list, _ := doc["data"].([]any)
	if len(list) == 0 {
		t.Log("account has no monitors; per-monitor checks skipped")
	} else {
		id := list[0].(map[string]any)["id"].(string)
		for _, args := range [][]string{{"status", id}, {"monitors", "get", id}, {"monitors", "get", id, "--full"}} {
			if code, _, stderr := liveRun(t, args...); code != 0 {
				t.Errorf("%v: exit %d %s", args, code, stderr)
			}
		}
		if code, _, _ := liveRun(t, "monitors", "get", "1"); code != 4 && code != 1 {
			t.Errorf("unknown monitor: exit %d, want 4 (or 1 if Site24x7 does not say 404)", code)
		}
		liveReports(t, id)
	}

	liveDashboards(t)

	if os.Getenv("S247_RECORD") == "1" {
		record(t, list)
	}
}

// liveReports runs every report command once for one monitor. "logs search"
// is experimental and has no live test.
func liveReports(t *testing.T, id string) {
	t.Helper()
	for _, args := range [][]string{
		{"reports", "availability", id},
		{"reports", "availability", id, "--period", "7d", "--locations"},
		{"reports", "availability", id, "--from", "2d", "--to", "1d"},
		{"reports", "performance", id},
		{"reports", "performance", id, "--period", "7d", "--granularity", "daily"},
		{"reports", "outages", id, "--period", "30d"},
		{"reports", "alarms"},
		{"reports", "alarms", id},
		{"logs", "monitor", id, "--limit", "5"},
		{"logs", "monitor", id, "--from", "6h", "--metrics", "--limit", "5"},
		{"logs", "monitor", id, "--by-location", "--limit", "5"},
		{"reports", "outages", id, "--period", "7d"},
	} {
		code, doc, stderr := liveRun(t, args...)
		if code != 0 {
			t.Errorf("%v: exit %d %s", args, code, stderr)
			continue
		}
		if m, ok := doc["data"].(map[string]any); ok && m["report"] == nil {
			t.Errorf("%v: no report info: %s", args, toJSON(doc))
		}
	}
}

// record saves scrubbed raw responses. One Scrubber for all files keeps IDs
// and names consistent across them.
func record(t *testing.T, monitors []any) {
	t.Helper()
	paths := map[string][]string{
		"status_count.json":      {"/monitors/status/count"},
		"current_status.json":    {"/current_status"},
		"monitors.json":          {"/monitors"},
		"monitor_groups.json":    {"/monitor_groups"},
		"report_alarms.json":     {"/reports/alarm", "-q", "period=1"},
		"dashboard_views.json":   {"/dashboard_views"},
		"location_template.json": {"/location_template"},
	}
	if len(monitors) > 0 {
		id := monitors[0].(map[string]any)["id"].(string)
		paths["current_status_monitor.json"] = []string{"/current_status/" + id}
		paths["monitor.json"] = []string{"/monitors/" + id}
		paths["report_availability.json"] = []string{"/availability/monitor/" + id, "-q", "period=1"}
		paths["report_availability_summary.json"] = []string{"/reports/availability_summary/" + id, "-q", "period=2"}
		paths["report_performance.json"] = []string{"/reports/performance/" + id, "-q", "period=1", "-q", "unit_of_time=2"}
		paths["report_outage.json"] = []string{"/reports/outage/" + id, "-q", "period=5"}
		paths["report_alarm_monitor.json"] = []string{"/reports/alarm/" + id, "-q", "period=1"}
		paths["log_report.json"] = []string{"/reports/log_reports/" + id, "-q", "date=" + time.Now().Format("2006-01-02")}
	}
	names := make([]string, 0, len(paths))
	for n := range paths {
		names = append(names, n)
	}
	sort.Strings(names) // fixed order keeps scrubbed IDs stable between runs
	if err := os.MkdirAll(recordedDir, 0o750); err != nil {
		t.Fatal(err)
	}
	s := scrub.New()
	for _, name := range names {
		p := paths[name]
		var out, errb bytes.Buffer
		code := Execute(context.Background(), &Deps{Stdout: &out, Stderr: &errb, IsTTY: func() bool { return false }}, append(append([]string{"api"}, p...), "-o", "json"))
		if code != 0 {
			t.Errorf("record %s: exit %d %s", p, code, errb.String())
			continue
		}
		body := out.Bytes()
		if name == "current_status.json" {
			body = trimCurrentStatus(t, body, 10)
		}
		clean, err := s.JSON(body)
		if err != nil {
			t.Fatal(err)
		}
		if leaks := scrub.Leaks(clean); len(leaks) > 0 {
			t.Errorf("record %s: not written, scrubber left %v", name, leaks)
			continue
		}
		if err := os.WriteFile(filepath.Join(recordedDir, name), append(clean, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s (review before committing)", name)
	}
}

// trimCurrentStatus keeps about max monitors, preferring ones that add a new
// status/type combination, so the fixture stays small but representative.
func trimCurrentStatus(t *testing.T, b []byte, max int) []byte {
	t.Helper()
	var doc struct {
		Data struct {
			Groups   []map[string]any `json:"monitor_groups"`
			Monitors []map[string]any `json:"monitors"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	kept := 0
	pick := func(ms []map[string]any, limit int) []map[string]any {
		var out []map[string]any
		for _, m := range ms {
			k := toJSON(m["status"]) + "/" + toJSON(m["monitor_type"])
			if seen[k] || kept >= limit {
				continue
			}
			seen[k] = true
			kept++
			out = append(out, m)
		}
		return out
	}
	monitors := pick(doc.Data.Monitors, max)
	var groups []map[string]any
	for _, g := range doc.Data.Groups {
		gm, _ := g["monitors"].([]any)
		ms := make([]map[string]any, 0, len(gm))
		for _, m := range gm {
			if mm, ok := m.(map[string]any); ok {
				ms = append(ms, mm)
			}
		}
		if keep := pick(ms, max); len(keep) > 0 {
			g["monitors"] = keep
			groups = append(groups, g)
		}
	}
	out, err := json.Marshal(map[string]any{"data": map[string]any{"monitor_groups": groups, "monitors": monitors}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// TestRecordedFixturesHaveNoLeaks runs in CI: any committed recorded fixture
// must pass the leak check.
func TestRecordedFixturesHaveNoLeaks(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(recordedDir, "*.json"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if leaks := scrub.Leaks(b); len(leaks) > 0 {
			t.Errorf("%s: %v", f, leaks)
		}
	}
}

// liveDashboards gets the first dashboard, if any, and checks a missing one
// exits 4.
func liveDashboards(t *testing.T) {
	t.Helper()
	_, doc, _ := liveRun(t, "dashboards", "list", "--limit", "1")
	if list, _ := doc["data"].([]any); len(list) > 0 {
		id := list[0].(map[string]any)["id"].(string)
		if code, _, stderr := liveRun(t, "dashboards", "get", id); code != 0 {
			t.Errorf("dashboards get: exit %d %s", code, stderr)
		}
	}
	if code, _, _ := liveRun(t, "dashboards", "get", "1"); code != 4 {
		t.Errorf("unknown dashboard: exit %d, want 4", code)
	}
}

// TestLiveEnvToken checks headless/CI use against the real API: a fresh
// access token from the stored login is passed only as S247_ACCESS_TOKEN,
// with an empty config dir. The token is never printed.
func TestLiveEnvToken(t *testing.T) {
	if os.Getenv("S247_LIVE_TEST") != "1" {
		t.Skip("set S247_LIVE_TEST=1 to call the real Site24x7 API")
	}
	s, err := config.Load(os.Getenv, "", "")
	if err != nil {
		t.Fatal(err)
	}
	m := &auth.Manager{Store: auth.DefaultStore(s.ConfigDir, os.Getenv), Profile: s.Profile, Now: time.Now}
	tok, err := m.Token(context.Background(), false)
	if err != nil {
		t.Fatalf("no usable stored login: %v", err)
	}
	dir := t.TempDir()
	env := map[string]string{"S247_ACCESS_TOKEN": tok.AccessToken, "S247_DC": tok.DC, "S247_CONFIG_DIR": dir, "S247_TOKEN_STORE": "file", "CI": "true"}
	run := func(args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		code := Execute(context.Background(), &Deps{Stdout: &out, Stderr: &errb, IsTTY: func() bool { return false },
			Env: func(k string) string { return env[k] }}, args)
		return code, out.String(), errb.String()
	}
	for _, args := range [][]string{{"auth", "status", "--verify"}, {"status"}, {"monitors", "list", "--limit", "3"}, {"dashboards", "list"}} {
		code, out, errs := run(args...)
		if code != 0 {
			t.Errorf("%v: exit %d %s", args, code, errs)
			continue
		}
		if !json.Valid([]byte(out)) {
			t.Errorf("%v: piped output is not JSON", args)
		}
		if strings.Contains(out+errs, tok.AccessToken) {
			t.Fatalf("%v: output contains the access token", args)
		}
	}
	if _, out, _ := run("auth", "status"); !strings.Contains(out, `"token_store":"env"`) {
		t.Error("auth status should report token_store env")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("env-token run wrote %d files to the config dir", len(entries))
	}
	env["S247_ACCESS_TOKEN"] = "1000.notarealtoken.notarealtoken"
	if code, _, _ := run("status"); code != 3 {
		t.Errorf("bad env token: exit %d, want 3", code)
	}
}
