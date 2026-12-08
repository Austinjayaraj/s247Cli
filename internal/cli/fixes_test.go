package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Austinjayaraj/s247Cli/internal/output"
)

// Fix 1: report windows that end before now.

func TestOutagesDefaultWindowEndsNow(t *testing.T) {
	h := reportsHarness(t)
	if code := h.run("reports", "outages", "113770000021689043"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	q := lastQuery(t, h)
	end, err := time.Parse("2006-01-02T15:04:05-0700", q.Get("end_date"))
	if q.Get("period") != "50" || err != nil || time.Since(end) > time.Minute {
		t.Errorf("default window must end now: %v", q)
	}
	start, _ := time.Parse("2006-01-02T15:04:05-0700", q.Get("start_date"))
	if d := end.Sub(start); d < 7*24*time.Hour-time.Minute || d > 7*24*time.Hour+time.Minute {
		t.Errorf("default window should span 7 days, got %v", d)
	}
	// An explicit --period is passed through unchanged.
	if code := h.run("reports", "outages", "113770000021689043", "--period", "7d"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if q := lastQuery(t, h); q.Get("period") != "2" || q.Get("start_date") != "" {
		t.Errorf("--period 7d: %v", q)
	}
}

func TestWarnWhenWindowEndsBeforeNow(t *testing.T) {
	h := reportsHarness(t) // agent mode: warnings are JSON lines on stderr
	// The docs fixtures' windows ended in 2016.
	for _, args := range [][]string{
		{"reports", "outages", "113770000021689043", "--period", "7d"},
		{"reports", "alarms", "--period", "7d"},
		{"reports", "availability", "113770000025720011", "--period", "7d"},
		{"reports", "performance", "113770000021171001", "--period", "7d"},
	} {
		if code := h.run(args...); code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, h.stderr.String())
		}
		var w struct {
			Warning struct{ Code, Message, WindowEnd string } `json:"warning"`
		}
		line := strings.TrimSpace(h.stderr.String())
		if err := json.Unmarshal([]byte(line), &w); err != nil || w.Warning.Code != "window_ends_before_now" || !strings.Contains(w.Warning.Message, "--from") {
			t.Errorf("%v: want a window_ends_before_now warning, stderr %q", args, line)
		}
		if !json.Valid(h.stdout.Bytes()) {
			t.Errorf("%v: stdout must stay one JSON document", args)
		}
	}
	// --to makes an old end deliberate: no warning.
	if code := h.run("reports", "outages", "113770000021689043", "--from", "2016-04-12", "--to", "2016-04-20"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if h.stderr.Len() != 0 {
		t.Errorf("no warning expected with --to: %q", h.stderr.String())
	}
}

func TestWarningIsPlainTextForPeople(t *testing.T) {
	h := reportsHarness(t)
	h.env["S247_AGENT"] = "0"
	h.tty = true
	if code := h.run("reports", "outages", "113770000021689043", "--period", "7d"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.HasPrefix(h.stderr.String(), "Warning: ") {
		t.Errorf("stderr %q", h.stderr.String())
	}
}

// Fix 2: no raw JSON in tables.

func TestStatusTablesHaveNoRawJSON(t *testing.T) {
	h := loggedIn(t)
	h.env["S247_AGENT"] = "0"
	h.tty = true
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"status", "355000002275036"}, []string{"NAME", "STATUS", "LAST_POLLED"}},
		{[]string{"status", "--type", "DNS"}, []string{"type DNS  total ", "ID", "NAME", "STATUS"}},
		{[]string{"status", "--group", "355000002275032"}, []string{"Group ", "ID", "NAME"}},
		{[]string{"status"}, []string{"total 3  up 1  down 1"}},
	} {
		if code := h.run(tc.args...); code != 0 {
			t.Fatalf("%v: exit %d: %s", tc.args, code, h.stderr.String())
		}
		out := h.stdout.String()
		if strings.ContainsAny(out, "{}") {
			t.Errorf("%v: table has raw JSON:\n%s", tc.args, out)
		}
		for _, w := range tc.want {
			if !strings.Contains(out, w) {
				t.Errorf("%v: missing %q in:\n%s", tc.args, w, out)
			}
		}
	}
}

func TestStatusTypeJSONHasCounts(t *testing.T) {
	h := loggedIn(t)
	h.env["S247_AGENT"] = "1"
	if code := h.run("status", "--type", "DNS"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	d := h.json()["data"].(map[string]any)
	c, ok := d["counts"].(map[string]any)
	if !ok || c["total"] == nil || d["monitors"] == nil {
		t.Errorf("--type JSON %v", d)
	}
}

// Fix 3: logs monitor grouped by poll time, location names.

func TestLogsMonitorGroupedByPoll(t *testing.T) {
	h := reportsHarness(t)
	if code := h.run("logs", "monitor", "726000000002466"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	rows := h.json()["data"].([]any)
	if len(rows) != 3 {
		t.Fatalf("want 3 poll times, got %d: %v", len(rows), rows)
	}
	newest, mid, oldest := rows[0].(map[string]any), rows[1].(map[string]any), rows[2].(map[string]any)
	// 10:10: both down (one location unknown to the template).
	if newest["status"] != "down" || newest["down"] != 2.0 || newest["locations"] != 2.0 || newest["down_at"] != nil {
		t.Errorf("10:10 %v", newest)
	}
	if r := newest["reasons"].([]any); len(r) != 2 {
		t.Errorf("distinct reasons %v", r)
	}
	// 10:05: one of two down, named.
	if mid["status"] != "partial" || mid["down"] != 1.0 {
		t.Errorf("10:05 %v", mid)
	}
	if at := mid["down_at"].([]any); len(at) != 1 || at[0] != "Fremont-CA - US" {
		t.Errorf("down_at should use location names: %v", at)
	}
	if oldest["status"] != "up" || oldest["response_ms"] != 200.0 {
		t.Errorf("10:00 %v (response_ms is the mean)", oldest)
	}
	// --down keeps poll times with any failure.
	if code := h.run("logs", "monitor", "726000000002466", "--down"); code != 0 {
		t.Fatal(code)
	}
	if rows := h.json()["data"].([]any); len(rows) != 2 {
		t.Errorf("--down rows %v", rows)
	}
}

func TestLogsMonitorByLocation(t *testing.T) {
	h := reportsHarness(t)
	if code := h.run("logs", "monitor", "726000000002466", "--by-location"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	rows := h.json()["data"].([]any)
	if len(rows) != 6 {
		t.Fatalf("want 6 rows, got %d", len(rows))
	}
	var named, byID int
	for _, r := range rows {
		m := r.(map[string]any)
		if m["location"] != nil && m["location_id"] == nil {
			named++
		}
		if m["location"] == nil && m["location_id"] == "99" {
			byID++
		}
	}
	if named != 5 || byID != 1 {
		t.Errorf("want 5 named rows and 1 unknown ID, got %d and %d", named, byID)
	}
}

func TestLogsMonitorWithoutLocationNames(t *testing.T) {
	h := reportsHarness(t)
	h.routes["/location_template"] = `HTTP 500 {"code":500,"message":"down"}`
	if code := h.run("logs", "monitor", "726000000002466", "--by-location"); code != 0 {
		t.Fatalf("a failed name lookup must not fail the command: exit %d %s", code, h.stderr.String())
	}
	for _, r := range h.json()["data"].([]any) {
		if r.(map[string]any)["location_id"] == nil {
			t.Fatalf("without names, rows keep location_id: %v", r)
		}
	}
}

func TestLogsMonitorGroupedIsSmaller(t *testing.T) {
	h := reportsHarness(t)
	h.run("logs", "monitor", "726000000002466")
	grouped := h.stdout.Len()
	h.run("logs", "monitor", "726000000002466", "--by-location")
	if detailed := h.stdout.Len(); grouped >= detailed {
		t.Errorf("grouped %d bytes should be smaller than by-location %d", grouped, detailed)
	}
}

// Fix 4: truncated table footer and meta.total.

func TestTruncatedFooterAndTotal(t *testing.T) {
	h := loggedIn(t)
	h.env["S247_AGENT"] = "0"
	h.tty = true
	if code := h.run("monitors", "list", "--limit", "1"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.HasSuffix(h.stdout.String(), "\nshowing 1 of 2, use --limit 0 for all\n") {
		t.Errorf("footer missing:\n%s", h.stdout.String())
	}
	if code := h.run("monitors", "list"); code != 0 {
		t.Fatal(code)
	}
	if strings.Contains(h.stdout.String(), "showing") {
		t.Error("no footer when nothing was cut")
	}
	h.env["S247_AGENT"] = "1"
	if code := h.run("monitors", "list", "--limit", "1"); code != 0 {
		t.Fatal(code)
	}
	m := h.json()["meta"].(map[string]any)
	if m["total"] != 2.0 || m["count"] != 1.0 || m["truncated"] != true {
		t.Errorf("meta %v", m)
	}
	if strings.Contains(h.stdout.String(), "showing") {
		t.Error("JSON output must not get the table footer")
	}
	if code := h.run("monitors", "list"); code != 0 {
		t.Fatal(code)
	}
	if _, has := h.json()["meta"].(map[string]any)["total"]; has {
		t.Error("total only when truncated")
	}
}

// Fix 5: version is stamped at build time; the default says so.
func TestVersionDefaultsAreDevBuild(t *testing.T) {
	if version != "dev" || commit != "none" || date != "unknown" {
		t.Skip("binary built with ldflags")
	}
	h := newHarness(t)
	h.env["S247_AGENT"] = "1"
	if code := h.run("version"); code != output.ExitOK {
		t.Fatal(code)
	}
	if d := h.json()["data"].(map[string]any); d["version"] != "dev" {
		t.Errorf("%v", d)
	}
}
