package cli

import (
	"net/url"
	"strings"
	"testing"
)

// reportsHarness is loggedIn plus the report docs fixtures.
func reportsHarness(t *testing.T) *harness {
	t.Helper()
	h := loggedIn(t)
	h.env["S247_AGENT"] = "1"
	for path, f := range map[string]string{
		"/availability/monitor/113770000025720011": "report_availability.json",
		"/reports/availability_summary/123123123":  "report_availability_summary.json",
		"/reports/performance/113770000021171001":  "report_performance.json",
		"/reports/outage/113770000021689043":       "report_outage.json",
		"/reports/alarm":                           "report_alarms.json",
		"/reports/alarm/113770000021689043":        "report_alarm_monitor.json",
		"/reports/log_reports/726000000002465":     "log_report_period.json",
		"/reports/log_reports/726000000002466":     "log_report_locations.json",
		"/location_template":                       "location_template.json",
	} {
		h.routes[path] = docFixture(t, f)
	}
	return h
}

func lastQuery(t *testing.T, h *harness) url.Values {
	t.Helper()
	reqs := h.requests()
	last := reqs[len(reqs)-1].URL
	for i := len(reqs) - 1; i >= 0; i-- { // skip the location-name lookup
		if !strings.HasPrefix(reqs[i].URL, "/location_template") {
			last = reqs[i].URL
			break
		}
	}
	u, err := url.Parse(last)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}

func TestReportsAvailability(t *testing.T) {
	h := reportsHarness(t)
	if code := h.run("reports", "availability", "113770000025720011", "--period", "7d"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	data := h.json()["data"].(map[string]any)
	if data["summary"].(map[string]any)["downtime_pct"] != 100.0 {
		t.Errorf("data %v", data)
	}
	if q := lastQuery(t, h); q.Get("period") != "2" {
		t.Errorf("query %v", q)
	}
	if h.requests()[0].Accept != "application/json; version=2.0" {
		t.Errorf("accept %q", h.requests()[0].Accept)
	}

	if code := h.run("reports", "availability", "123123123", "--locations", "--from", "2026-12-01", "--to", "2026-12-02"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	data = h.json()["data"].(map[string]any)
	if len(data["locations"].([]any)) != 2 {
		t.Errorf("locations %v", data["locations"])
	}
	q := lastQuery(t, h)
	if q.Get("period") != "50" || !strings.HasPrefix(q.Get("start_date"), "2026-12-01T00:00:00") || !strings.HasPrefix(q.Get("end_date"), "2026-12-02T00:00:00") {
		t.Errorf("custom window query %v", q)
	}
}

func TestReportsPerformanceFlags(t *testing.T) {
	h := reportsHarness(t)
	if code := h.run("reports", "performance", "113770000021171001", "--granularity", "daily", "--location", "7", "--points"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	m := h.json()["data"].(map[string]any)["metrics"].([]any)[0].(map[string]any)
	if m["unit"] != "ms" || len(m["points"].([]any)) != 3 {
		t.Errorf("metric %v", m)
	}
	q := lastQuery(t, h)
	if q.Get("unit_of_time") != "3" || q.Get("locations") != "7" || q.Get("period") != "1" {
		t.Errorf("query %v", q)
	}
}

func TestReportsOutagesAndAlarms(t *testing.T) {
	h := reportsHarness(t)
	if code := h.run("reports", "outages", "113770000021689043"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	out := h.json()
	q := lastQuery(t, h)
	if len(out["data"].(map[string]any)["outages"].([]any)) != 1 || q.Get("period") != "50" || q.Get("start_date") == "" || q.Get("end_date") == "" {
		t.Errorf("outages default should be a window up to now (period 50): %v %v", q, out)
	}

	if code := h.run("reports", "alarms", "--limit", "2"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	out = h.json()
	if len(out["data"].(map[string]any)["outages"].([]any)) != 2 || out["meta"].(map[string]any)["truncated"] != true {
		t.Errorf("alarms %v", out)
	}
	if !strings.HasPrefix(h.requests()[len(h.requests())-1].URL, "/reports/alarm?") {
		t.Errorf("all-monitor alarms must use /reports/alarm (the docs' /reports/alarms is wrong)")
	}

	if code := h.run("reports", "alarms", "113770000021689043"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	if h.json()["data"].(map[string]any)["summary"] == nil {
		t.Error("per-monitor alarms include a summary")
	}
}

func TestReportsTables(t *testing.T) {
	h := reportsHarness(t)
	delete(h.env, "S247_AGENT")
	h.tty = true
	if code := h.run("reports", "alarms", "113770000021689043"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	out := h.stdout.String()
	for _, want := range []string{"FEB18-3  Past 1 day", "availability 0.005%  down 2", "MONITOR", "maintenance"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q:\n%s", want, out)
		}
	}
}

func TestReportsUsageErrors(t *testing.T) {
	h := reportsHarness(t)
	for _, args := range [][]string{
		{"reports", "availability", "abc"},
		{"reports", "availability", "1", "--period", "fortnight"},
		{"reports", "availability", "1", "--to", "2026-12-01"},
		{"reports", "availability", "1", "--from", "2026-12-02", "--to", "2026-12-01"},
		{"reports", "performance", "1", "--granularity", "minutely"},
		{"reports", "performance", "1", "--location", "x"},
		{"reports", "outages"},
		{"reports", "alarms", "../x"},
		{"logs", "monitor", "1", "--date", "07-12-2026"},
		{"logs", "monitor", "1", "--date", "2026-12-07", "--from", "2h"},
		{"logs", "search"},
		{"logs", "search", "--query", "x", "--limit", "1001"},
		{"api", "C:/Program Files/Git/monitors"},
	} {
		if code := h.run(args...); code != 2 {
			t.Errorf("%v: exit %d, want 2 (%s)", args, code, h.stderr.String())
		}
	}
	if len(h.requests()) != 0 {
		t.Errorf("usage errors must not call the API: %v", h.requests())
	}
}

func TestLogsMonitor(t *testing.T) {
	h := reportsHarness(t)
	if code := h.run("logs", "monitor", "726000000002465", "--date", "2015-01-11", "--metrics"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	out := h.json()
	rows := out["data"].([]any)
	if len(rows) != 2 || rows[0].(map[string]any)["metrics"] == nil {
		t.Errorf("rows %v", rows)
	}
	if q := lastQuery(t, h); q.Get("date") != "2015-01-11" {
		t.Errorf("query %v", q)
	}
	if code := h.run("logs", "monitor", "726000000002465", "--from", "2026-12-01T10:00:00", "--down"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	if rows := h.json()["data"].([]any); len(rows) != 0 {
		t.Errorf("--down keeps only failed polls: %v", rows)
	}
	q := lastQuery(t, h)
	if !strings.HasPrefix(q.Get("start_date"), "2026-12-01T10:00:00") || q.Get("end_date") == "" || q.Get("date") != "" {
		t.Errorf("period query %v", q)
	}
}

func TestLogsSearch(t *testing.T) {
	h := reportsHarness(t)
	h.routes["/applog/search/01-12-2026 10:00:00/01-12-2026 11:00:00/1-50/asc"] = `{"code":0,"message":"success","data":` + logSearchFixture + `}`
	code := h.run("logs", "search", "--query", `logtype="Infrastructure Events"`,
		"--from", "2026-12-01T10:00:00", "--to", "2026-12-01T11:00:00", "--limit", "50", "--asc")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	out := h.json()
	data := out["data"].(map[string]any)
	if data["total"] != 3.0 || len(data["entries"].([]any)) != 1 || out["meta"].(map[string]any)["truncated"] != true {
		t.Errorf("out %v", out)
	}
	reqs := h.requests()
	if q := lastQuery(t, h); q.Get("query") != `logtype="Infrastructure Events"` {
		t.Errorf("query %v (%s)", q, reqs[len(reqs)-1].URL)
	}

	h.routes["/applog/search/01-12-2026 10:00:00/01-12-2026 11:00:00/1-100/desc"] = `{"code":0,"message":"success","data":{"ErrorCode":"1500"}}`
	if code := h.run("logs", "search", "--query", "x", "--from", "2026-12-01T10:00:00", "--to", "2026-12-01T11:00:00"); code != 1 {
		t.Errorf("ErrorCode != 0 should fail with exit 1, got %d", code)
	}
}

const logSearchFixture = `{"ErrorCode":"0","numFound":3,"docs":[{"_zl_timestamp":"1796728096010","severity":"Down","message":"m"}]}`

func TestHelpMarksLogsSearchExperimental(t *testing.T) {
	h := newHarness(t)
	h.run("logs", "--help")
	if !strings.Contains(h.stdout.String(), "Search AppLogs (EXPERIMENTAL)") {
		t.Errorf("logs --help:\n%s", h.stdout.String())
	}
	h.run("logs", "search", "--help")
	if !strings.HasPrefix(strings.TrimSpace(h.stdout.String()), "EXPERIMENTAL") {
		t.Errorf("logs search --help:\n%s", h.stdout.String())
	}
}
