package cli

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Austinjayaraj/s247Cli/internal/output"
)

func dashboardsHarness(t *testing.T) *harness {
	t.Helper()
	h := loggedIn(t)
	h.env["S247_AGENT"] = "1"
	h.routes["/dashboard_views"] = docFixture(t, "dashboard_views.json")
	h.routes["/dashboard_views/113770000041403073"] = docFixture(t, "dashboard_view.json")
	h.routes["/dashboard_views/999"] = `HTTP 404 {"code":1150,"message":"Dashboard not found"}`
	return h
}

func TestDashboardsListCompactHidesShareLinks(t *testing.T) {
	h := dashboardsHarness(t)
	if code := h.run("dashboards", "list"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	if strings.Contains(h.stdout.String(), "dv.do") {
		t.Fatalf("compact output leaked a share link: %s", h.stdout.String())
	}
	out := h.json()
	list := out["data"].([]any)
	if len(list) != 2 {
		t.Fatalf("want 2 dashboards, got %v", list)
	}
	first := list[0].(map[string]any)
	if first["id"] != "113770000041403073" || first["name"] != "NOC Plasma Dashboard" || first["selection"] != "monitor_groups" {
		t.Errorf("first %v", first)
	}
	if g := first["monitor_group_ids"].([]any); len(g) != 1 || g[0] != "113770000026704011" {
		t.Errorf("groups %v", g)
	}
	second := list[1].(map[string]any)
	if second["selection"] != "monitors" || len(second["monitor_ids"].([]any)) != 2 {
		t.Errorf("second %v", second)
	}
	if out["meta"].(map[string]any)["count"] != 2.0 {
		t.Errorf("meta %v", out["meta"])
	}
	if r := h.requests(); r[0].URL != "/dashboard_views" || r[0].Accept != "application/json; version=2.0" {
		t.Errorf("request %+v", r[0])
	}
}

func TestDashboardsListFilterLimitFull(t *testing.T) {
	h := dashboardsHarness(t)
	if code := h.run("dashboards", "list", "--name", "CHECKOUT"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if l := h.json()["data"].([]any); len(l) != 1 {
		t.Errorf("--name: %v", l)
	}
	if code := h.run("dashboards", "list", "--limit", "1"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if m := h.json()["meta"].(map[string]any); m["truncated"] != true || m["count"] != 1.0 {
		t.Errorf("--limit meta %v", m)
	}
	if code := h.run("dashboards", "list", "--full"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(h.stdout.String(), "permalink") {
		t.Errorf("--full should keep the API record: %s", h.stdout.String())
	}
	if code := h.run("dashboards", "list", "--name", "nothing-matches"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if l, ok := h.json()["data"].([]any); !ok || len(l) != 0 {
		t.Errorf("no match should give [], got %s", h.stdout.String())
	}
}

func TestDashboardsGet(t *testing.T) {
	h := dashboardsHarness(t)
	if code := h.run("dashboards", "get", "113770000041403073"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	d := h.json()["data"].(map[string]any)
	if d["name"] != "NOC Plasma Dashboard" || d["layout"] != 1.0 {
		t.Errorf("%v", d)
	}
	if code := h.run("dashboards", "get", "999"); code != output.ExitNotFound {
		t.Errorf("missing dashboard: exit %d, want 4", code)
	}
	before := len(h.requests())
	for _, bad := range []string{"../monitors", "12a", "1/2"} {
		if code := h.run("dashboards", "get", bad); code != output.ExitUsage {
			t.Errorf("%q: exit %d, want 2", bad, code)
		}
	}
	if len(h.requests()) != before {
		t.Error("a rejected ID still reached the API")
	}
}

func schemaOf(t *testing.T, h *harness, args ...string) schemaDoc {
	t.Helper()
	if code := h.run(append([]string{"schema"}, args...)...); code != 0 {
		t.Fatalf("schema exit %d: %s", code, h.stderr.String())
	}
	var env struct {
		Data schemaDoc `json:"data"`
	}
	if err := json.Unmarshal(h.stdout.Bytes(), &env); err != nil {
		t.Fatalf("schema is not JSON: %v", err)
	}
	return env.Data
}

func TestSchemaCoversEveryCommand(t *testing.T) {
	h := newHarness(t) // no login needed
	h.tty = true       // still JSON on a terminal
	doc := schemaOf(t, h)
	if !doc.ReadOnly || doc.Name != "s247cli" {
		t.Errorf("header %+v", doc)
	}
	got := map[string]schemaCmd{}
	for _, c := range doc.Commands {
		got[c.Command] = c
	}
	root := NewRootCmd(&Deps{Env: func(string) string { return "" }})
	for _, c := range allCommands(root) {
		if !c.Runnable() || c.Hidden || c.Name() == "help" || isCompletion(c) {
			continue
		}
		path := strings.TrimSpace(strings.TrimPrefix(c.CommandPath(), "s247cli"))
		sc, ok := got[path]
		switch {
		case !ok:
			t.Errorf("%q missing from schema", path)
		case sc.Output == "":
			t.Errorf("%q has no output shape (use apiDoc)", path)
		case sc.API != nil && (len(sc.API.Endpoints) == 0 || sc.API.Version == ""):
			t.Errorf("%q has incomplete API info %+v", path, sc.API)
		}
		if sc.API != nil {
			for _, ep := range sc.API.Endpoints {
				if !strings.HasPrefix(ep, "GET /") {
					t.Errorf("%q endpoint %q is not a GET", path, ep)
				}
			}
		}
	}
	for _, want := range []string{"dashboards list", "dashboards get", "schema", "status", "reports availability", "logs search"} {
		if _, ok := got[want]; !ok {
			t.Errorf("schema lacks %q", want)
		}
	}
	if d := got["dashboards list"]; d.API == nil || d.API.Scope != "Site24x7.Reports.Read" {
		t.Errorf("dashboards list api %+v", d.API)
	}
	if !strings.Contains(got["logs search"].Note, "EXPERIMENTAL") {
		t.Error("logs search should be marked experimental")
	}
	if len(doc.GlobalFlags) == 0 || doc.Env["S247_ACCESS_TOKEN"] == "" {
		t.Errorf("globals %+v env %v", doc.GlobalFlags, doc.Env)
	}
	if !sort.SliceIsSorted(doc.Commands, func(i, j int) bool { return doc.Commands[i].Command < doc.Commands[j].Command }) {
		t.Error("commands not sorted")
	}
}

func TestSchemaSubtreeAndUnknown(t *testing.T) {
	h := newHarness(t)
	doc := schemaOf(t, h, "reports")
	if len(doc.Commands) != 4 {
		t.Errorf("reports subtree: %d commands", len(doc.Commands))
	}
	if code := h.run("schema", "nope"); code != output.ExitNotFound {
		t.Errorf("unknown command: exit %d", code)
	}
	if code := h.run("schema", "-o", "yaml"); code != 0 || !strings.Contains(h.stdout.String(), "commands:") {
		t.Errorf("yaml: exit %d", code)
	}
}

func TestSchemaExitCodesMatchConstants(t *testing.T) {
	for _, c := range []int{output.ExitOK, output.ExitAPI, output.ExitUsage, output.ExitAuth, output.ExitNotFound, output.ExitRetry} {
		if exitCodes[strconv.Itoa(c)] == "" {
			t.Errorf("exit code %d undocumented in schema", c)
		}
	}
	if len(exitCodes) != 6 {
		t.Errorf("schema lists %d exit codes, constants define 6", len(exitCodes))
	}
}

// TestEveryCommandIsGETOnly runs every API command against a server that
// fails the test on any method other than GET. The client only builds GET
// requests; this keeps it that way as commands are added.
func TestEveryCommandIsGETOnly(t *testing.T) {
	h := dashboardsHarness(t)
	id := "355000002275036"
	runs := [][]string{
		{"status"}, {"status", "--all"}, {"status", id},
		{"monitors", "list"}, {"monitors", "get", id}, {"monitors", "groups", "list"}, {"monitors", "groups", "get", "113770000041271035"},
		{"reports", "availability", id}, {"reports", "performance", id}, {"reports", "outages", id}, {"reports", "alarms"},
		{"logs", "monitor", id}, {"logs", "search", "--query", `logtype="x"`},
		{"dashboards", "list"}, {"dashboards", "get", "113770000041403073"},
		{"api", "/monitors"}, {"auth", "status", "--verify"},
	}
	var ran []string
	for _, args := range runs {
		n := len(h.requests())
		h.run(args...)
		if len(h.requests()) == n {
			t.Errorf("%v sent no API request", args)
		}
		ran = append(ran, strings.Join(args, " "))
	}
	for _, r := range h.requests() {
		if r.Method != http.MethodGet {
			t.Errorf("non-GET request: %s %s", r.Method, r.URL)
		}
	}
	// Every command that declares an API in the schema must be in runs.
	root := NewRootCmd(&Deps{Env: func(string) string { return "" }})
	for _, c := range buildSchema(root, root).Commands {
		if c.API == nil {
			continue
		}
		found := false
		for _, r := range ran {
			if r == c.Command || strings.HasPrefix(r, c.Command+" ") {
				found = true
			}
		}
		if !found {
			t.Errorf("%q calls the API but is not in the GET-only run list", c.Command)
		}
	}
}

// TestAccessTokenHeadless covers CI use: only S247_ACCESS_TOKEN, no stored
// login. Nothing may be written to the token store and nothing refreshed.
func TestAccessTokenHeadless(t *testing.T) {
	h := loggedIn(t)
	tok, err := h.store.Load("default")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(h.store.Path); err != nil {
		t.Fatal(err)
	}
	h.env["S247_ACCESS_TOKEN"] = tok.AccessToken
	h.env["S247_DC"] = "in"
	h.env["S247_CLIENT_ID"] = ""
	refreshesBefore := h.zoho.Calls["token"]

	for _, args := range [][]string{{"status"}, {"monitors", "list"}, {"auth", "status", "--verify"}} {
		if code := h.run(args...); code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, h.stderr.String())
		}
		if !json.Valid(h.stdout.Bytes()) {
			t.Fatalf("%v: piped output is not JSON: %s", args, h.stdout.String())
		}
	}
	if d := h.json()["data"].(map[string]any); d["token_store"] != "env" {
		t.Errorf("auth status token_store %v", d["token_store"])
	}
	if code := h.run("auth", "refresh"); code != output.ExitUsage {
		t.Errorf("auth refresh with env token: exit %d, want 2", code)
	}

	h.zoho.ExpireAll() // the CI token expires
	if code := h.run("monitors", "list"); code != output.ExitAuth {
		t.Errorf("expired env token: exit %d, want 3: %s", code, h.stderr.String())
	}
	if !strings.Contains(h.stderr.String(), "S247_ACCESS_TOKEN") {
		t.Errorf("error should name S247_ACCESS_TOKEN: %s", h.stderr.String())
	}
	if h.zoho.Calls["token"] != refreshesBefore {
		t.Error("an env token must never trigger a refresh")
	}
	if _, err := os.Stat(h.store.Path); !os.IsNotExist(err) {
		t.Errorf("token store was written in env-token mode (stat err %v)", err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(h.store.Path)); len(entries) != 0 {
		t.Errorf("config dir should stay empty, has %d entries", len(entries))
	}
}

func TestDashboardsRecordedLiveShape(t *testing.T) {
	h := dashboardsHarness(t)
	b, err := os.ReadFile(filepath.Join(recordedDir, "dashboard_views.json"))
	if err != nil {
		t.Fatal(err)
	}
	h.routes["/dashboard_views"] = string(b)
	if code := h.run("dashboards", "list"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	d := h.json()["data"].([]any)[0].(map[string]any)
	if d["selection"] != "all_monitors" || d["id"] == "" || d["name"] == "" {
		t.Errorf("%v", d)
	}
}
