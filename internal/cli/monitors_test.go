package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func docFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "docs", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// loggedIn returns a harness with a stored login and the docs fixtures routed.
func loggedIn(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	if code := h.run("auth", "login"); code != 0 {
		t.Fatalf("login exit %d: %s", code, h.stderr.String())
	}
	h.routes = map[string]string{
		"/monitors/status/count":                docFixture(t, "status_count.json"),
		"/current_status":                       docFixture(t, "current_status.json"),
		"/current_status/355000002275036":       docFixture(t, "current_status_monitor.json"),
		"/current_status/group/355000002275032": docFixture(t, "current_status_group.json"),
		"/current_status/type/DNS":              docFixture(t, "current_status_type.json"),
		"/monitors":                             docFixture(t, "monitors.json"),
		"/monitors/123412341234123411":          docFixture(t, "monitor.json"),
		"/monitors/name/My Site":                docFixture(t, "monitor.json"),
		"/monitor_groups":                       docFixture(t, "monitor_groups.json"),
		"/monitor_groups/113770000041271035":    docFixture(t, "monitor_group.json"),
		"/monitors/999":                         `HTTP 404 {"code":1150,"message":"Monitor not found"}`,
	}
	h.reqs = nil
	return h
}

func TestStatusOverviewShowsProblemsWorstFirst(t *testing.T) {
	h := loggedIn(t)
	h.env["S247_AGENT"] = "1"
	if code := h.run("status"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	out := h.json()
	data := out["data"].(map[string]any)
	counts := data["counts"].(map[string]any)
	if counts["total"] != 3.0 || counts["down"] != 1.0 || counts["trouble"] != 1.0 {
		t.Errorf("counts %v", counts)
	}
	ms := data["monitors"].([]any)
	if len(ms) != 2 {
		t.Fatalf("want 2 problem monitors (up filtered out), got %d: %v", len(ms), ms)
	}
	first := ms[0].(map[string]any)
	if first["status"] != "down" || first["name"] != "Zylker Server" {
		t.Errorf("first %v", first)
	}
	if _, has := first["value"]; has {
		t.Error(`"-" value should be omitted`)
	}
	if out["meta"].(map[string]any)["count"] != 2.0 {
		t.Errorf("meta %v", out["meta"])
	}
	// Server-side filter requested, no group/location noise.
	reqs := h.requests()
	last := reqs[len(reqs)-1].URL
	for _, want := range []string{"status_required=0%2C2%2C3%2C10", "group_required=false", "locations_required=false", "suspended_required=false"} {
		if !strings.Contains(last, want) {
			t.Errorf("request %s missing %s", last, want)
		}
	}
	if reqs[0].Accept != "application/json; version=2.0" {
		t.Errorf("accept %q", reqs[0].Accept)
	}
}

func TestStatusAllAndFilters(t *testing.T) {
	h := loggedIn(t)
	if code := h.run("status", "--all", "-o", "json"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	if n := len(h.json()["data"].(map[string]any)["monitors"].([]any)); n != 3 {
		t.Errorf("--all: %d monitors", n)
	}
	reqs := h.requests()
	if last := reqs[len(reqs)-1].URL; strings.Contains(last, "status_required") || !strings.Contains(last, "suspended_required=true") {
		t.Errorf("--all request %s", last)
	}

	if code := h.run("status", "--status", "up", "-o", "json"); code != 0 {
		t.Fatal(h.stderr.String())
	}
	ms := h.json()["data"].(map[string]any)["monitors"].([]any)
	if len(ms) != 1 || ms[0].(map[string]any)["value"] != "856 ms" {
		t.Errorf("--status up: %v", ms)
	}

	if code := h.run("status", "--all", "--limit", "1", "-o", "json"); code != 0 {
		t.Fatal(h.stderr.String())
	}
	meta := h.json()["meta"].(map[string]any)
	if meta["count"] != 1.0 || meta["truncated"] != true {
		t.Errorf("limit meta %v", meta)
	}
}

func TestStatusOneMonitorGroupAndType(t *testing.T) {
	h := loggedIn(t)
	if code := h.run("status", "355000002275036", "-o", "json"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	d := h.json()["data"].(map[string]any)
	if d["status"] != "up" || d["value"] != "4 ms" || len(d["locations"].([]any)) != 1 {
		t.Errorf("monitor %v", d)
	}

	if code := h.run("status", "--group", "355000002275032", "-o", "json"); code != 0 {
		t.Fatal(h.stderr.String())
	}
	g := h.json()["data"].(map[string]any)
	if g["name"] != "Group_monitor1" || g["status"] != "down" || len(g["monitors"].([]any)) != 1 {
		t.Errorf("group %v", g)
	}

	if code := h.run("status", "--type", "dns", "-o", "json"); code != 0 {
		t.Fatal(h.stderr.String())
	}
	ty := h.json()["data"].(map[string]any)
	if ty["type"] != "DNS" || len(ty["monitors"].([]any)) != 2 {
		t.Errorf("type %v", ty)
	}
}

func TestStatusUsageErrors(t *testing.T) {
	h := loggedIn(t)
	for _, args := range [][]string{
		{"status", "--status", "nope"},
		{"status", "--all", "--status", "down"},
		{"status", "12", "--type", "URL"},
		{"status", "../monitors"},
		{"status", "--group", "abc"},
	} {
		h.reqs = nil
		if code := h.run(append(args, "-o", "json")...); code != 2 {
			t.Errorf("%v: exit %d, want 2 (stderr %s)", args, code, h.stderr.String())
		}
		if h.stdout.Len() != 0 {
			t.Errorf("%v: stdout should be empty on error", args)
		}
		if len(h.requests()) != 0 {
			t.Errorf("%v: no API call expected, got %v", args, h.requests())
		}
	}
}

func TestStatusTableForHumans(t *testing.T) {
	h := loggedIn(t)
	h.tty = true
	if code := h.run("status"); code != 0 {
		t.Fatal(h.stderr.String())
	}
	out := h.stdout.String()
	if !strings.HasPrefix(out, "total 3  up 1  down 1") || !strings.Contains(out, "ID") || !strings.Contains(out, "Zylker Server") {
		t.Errorf("table:\n%s", out)
	}
}

func TestMonitorsList(t *testing.T) {
	h := loggedIn(t)
	if code := h.run("monitors", "list", "-o", "json"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	list := h.json()["data"].([]any)
	if len(list) != 2 {
		t.Fatalf("%v", list)
	}
	m := list[0].(map[string]any)
	if m["id"] != "726000000002101" || m["state"] != "active" || m["target"] != "site24x7.com" || m["check_frequency_min"] != 5.0 {
		t.Errorf("compact monitor %v", m)
	}
	if _, has := m["threshold_profile_id"]; has {
		t.Error("compact output must not include raw config")
	}

	if code := h.run("monitors", "list", "--type", "port_ftp", "-o", "json"); code != 0 {
		t.Fatal(h.stderr.String())
	}
	if l := h.json()["data"].([]any); len(l) != 1 || l[0].(map[string]any)["name"] != "FTP" {
		t.Errorf("--type: %v", l)
	}

	if code := h.run("monitors", "list", "--name", "dn", "--full", "-o", "json"); code != 0 {
		t.Fatal(h.stderr.String())
	}
	l := h.json()["data"].([]any)
	if len(l) != 1 || l[0].(map[string]any)["dns_port"] != "53" {
		t.Errorf("--full --name: %v", l)
	}

	if code := h.run("monitors", "list", "--state", "paused"); code != 2 {
		t.Errorf("bad --state exit %d", code)
	}
}

func TestMonitorsGetUsesV21ByIDAndName(t *testing.T) {
	h := loggedIn(t)
	if code := h.run("monitors", "get", "123412341234123411", "-o", "json"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	if d := h.json()["data"].(map[string]any); d["id"] != "123412341234123411" || d["type"] != "DNS" {
		t.Errorf("%v", d)
	}
	reqs := h.requests()
	if reqs[len(reqs)-1].Accept != "application/json; version=2.1" {
		t.Errorf("get by id accept %q", reqs[len(reqs)-1].Accept)
	}

	if code := h.run("monitors", "get", "My Site", "-o", "json"); code != 0 {
		t.Fatalf("by name exit %d: %s", code, h.stderr.String())
	}
	reqs = h.requests()
	if got := reqs[len(reqs)-1].URL; got != "/monitors/name/My%20Site" {
		t.Errorf("name path %q", got)
	}

	if code := h.run("monitors", "get", "999", "-o", "json"); code != 4 {
		t.Errorf("missing monitor exit %d, want 4 (stderr %s)", code, h.stderr.String())
	}
	if !strings.Contains(h.stderr.String(), `"code":"not_found"`) {
		t.Errorf("stderr %s", h.stderr.String())
	}
}

func TestMonitorGroups(t *testing.T) {
	h := loggedIn(t)
	if code := h.run("monitors", "groups", "list", "-o", "json"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	g := h.json()["data"].([]any)[0].(map[string]any)
	if g["name"] != "Group1" || g["monitor_count"] != 2.0 {
		t.Errorf("%v", g)
	}
	reqs := h.requests()
	if reqs[len(reqs)-1].Accept != "application/json; version=2.1" {
		t.Errorf("groups accept %q", reqs[len(reqs)-1].Accept)
	}
	if code := h.run("monitors", "groups", "get", "113770000041271035", "-o", "json"); code != 0 {
		t.Fatal(h.stderr.String())
	}
	if d := h.json()["data"].(map[string]any); d["monitor_count"] != 2.0 {
		t.Errorf("%v", d)
	}
	if code := h.run("monitors", "groups", "get", "x1"); code != 2 {
		t.Errorf("bad id exit %d", code)
	}
}

func TestAPICommand(t *testing.T) {
	h := loggedIn(t)
	if code := h.run("api", "/monitors", "-q", "a=1", "-o", "json"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	if l := h.json()["data"].([]any); len(l) != 2 {
		t.Errorf("%v", l)
	}
	reqs := h.requests()
	if reqs[len(reqs)-1].URL != "/monitors?a=1" {
		t.Errorf("url %s", reqs[len(reqs)-1].URL)
	}
	for _, bad := range [][]string{{"api", "https://evil.example/x"}, {"api", "/a/../b"}, {"api", "/x", "-q", "novalue"}} {
		if code := h.run(bad...); code != 2 {
			t.Errorf("%v exit %d", bad, code)
		}
	}
}

func TestDataCommandsNeedLogin(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{{"status"}, {"monitors", "list"}, {"api", "/monitors"}} {
		if code := h.run(args...); code != 3 {
			t.Errorf("%v: exit %d, want 3", args, code)
		}
	}
}
