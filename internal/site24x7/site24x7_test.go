package site24x7

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fixture returns the "data" of a docs sample in testdata/fixtures/docs.
func fixture(t *testing.T, name string) json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "docs", name))
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return env.Data
}

// Status IDs from https://www.site24x7.com/help/api/#status-constants.
func TestStatusConstantsMatchDocs(t *testing.T) {
	want := map[int]string{0: "down", 1: "up", 2: "trouble", 3: "critical", 5: "suspended", 7: "maintenance", 9: "discovery", 10: "configuration_error"}
	for id, name := range want {
		if got := StatusName(id); got != name {
			t.Errorf("StatusName(%d) = %q, want %q", id, got, name)
		}
		if got, err := ParseStatus(name); err != nil || got != id {
			t.Errorf("ParseStatus(%q) = %d, %v", name, got, err)
		}
	}
	if StatusName(4) != "unknown(4)" {
		t.Error("unknown status should be labelled")
	}
}

// State IDs from https://www.site24x7.com/help/api/#state-constants.
func TestStateConstantsMatchDocs(t *testing.T) {
	if StateName(0) != "active" || StateName(5) != "suspended" || StateName(1) != "unknown(1)" {
		t.Error("state names")
	}
}

func TestParseStatusList(t *testing.T) {
	got, err := ParseStatusList("Down, critical,down,config_error,2")
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{0, 2, 3, 10}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	if _, err := ParseStatusList("down,nope"); err == nil {
		t.Error("want error for unknown status")
	}
}

func TestParseCountsBothShapes(t *testing.T) {
	c, err := ParseCounts(fixture(t, "status_count.json"))
	if err != nil {
		t.Fatal(err)
	}
	if c != (Counts{Total: 3, Up: 1, Down: 1, Trouble: 1}) {
		t.Errorf("nested counts %+v", c)
	}
	flat, err := ParseCounts(json.RawMessage(`{"up":2,"down":"1","total":3}`))
	if err != nil || flat.Up != 2 || flat.Down != 1 || flat.Total != 3 {
		t.Errorf("flat counts %+v %v", flat, err)
	}
}

func TestParseCurrentStatus(t *testing.T) {
	cs, err := ParseCurrentStatus(fixture(t, "current_status.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cs.Monitors) != 3 || cs.Counts == nil || cs.Counts.Total != 3 {
		t.Fatalf("%+v", cs)
	}
	down := cs.Monitors[0]
	if down.Status != "down" || down.Value != "" || down.Metric != "" || down.Duration != "12 days 4 Hrs 55 Mins" || down.Tags[0] != "down_tag" {
		t.Errorf("down monitor %+v", down)
	}
	if up := cs.Monitors[1]; up.Value != "856 ms" || up.Metric != "Response Time" || up.Reason != "" {
		t.Errorf("up monitor %+v", up)
	}
	SortByStatus(cs.Monitors)
	if cs.Monitors[0].Status != "down" || cs.Monitors[1].Status != "trouble" || cs.Monitors[2].Status != "up" {
		t.Errorf("sort order %v %v %v", cs.Monitors[0].Status, cs.Monitors[1].Status, cs.Monitors[2].Status)
	}
}

func TestParseCurrentStatusFlattensGroups(t *testing.T) {
	raw := json.RawMessage(`{"monitors":[{"monitor_id":"1","name":"a","status":1}],
	  "monitor_groups":[{"group_name":"G","monitors":[{"monitor_id":"1","name":"a","status":1},{"monitor_id":"2","name":"b","status":0}]}]}`)
	cs, err := ParseCurrentStatus(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs.Monitors) != 2 || cs.Monitors[1].Group != "G" || cs.Monitors[0].Group != "" {
		t.Errorf("flatten/dedupe: %+v", cs.Monitors)
	}
}

func TestMonitorStatusLocationsAndAttributes(t *testing.T) {
	var rec map[string]any
	_ = json.Unmarshal(fixture(t, "current_status_monitor.json"), &rec)
	ms := MonitorStatusFrom(rec)
	if ms.Value != "4 ms" || len(ms.Locations) != 1 || ms.Locations[0].Name != "New Jersey - US" || ms.Locations[0].Value != "4 ms" || ms.Locations[0].Status != "up" {
		t.Errorf("%+v", ms)
	}
	cs, _ := ParseCurrentStatus(fixture(t, "current_status_type.json"))
	if len(cs.Monitors) != 2 || cs.Monitors[0].Value != "" || cs.Monitors[0].Metric != "" {
		t.Errorf("type status: %+v", cs.Monitors[0])
	}
}

func TestParseGroupStatus(t *testing.T) {
	g, err := ParseGroupStatus(fixture(t, "current_status_group.json"))
	if err != nil {
		t.Fatal(err)
	}
	if g.ID != "355000002275032" || g.Name != "Group_monitor1" || g.Status != "down" || len(g.Monitors) != 1 || g.Monitors[0].Group != "" {
		t.Errorf("%+v", g)
	}
	if g.Monitors[0].Locations != nil {
		t.Error("group view should drop per-location detail")
	}
	// Live: a location that has not polled yet has no status key.
	ms := MonitorStatusFrom(record{"monitor_id": "1", "status": 1.0, "locations": []any{map[string]any{"location_name": "Kolkata - IN"}, map[string]any{"location_name": "X", "status": 0.0, "attribute_value": "-"}}})
	if ms.Locations[0].Status != "" || ms.Locations[1].Status != "down" || ms.Locations[1].Value != "" {
		t.Errorf("locations %+v", ms.Locations)
	}
}

// Live /monitors records use "type" (not "monitor_type"); BGP keeps its
// target in "prefix" (seen on a real account, 2026-12-08).
func TestMonitorFromLiveShape(t *testing.T) {
	m := MonitorFrom(record{"monitor_id": "1", "display_name": "BGP Route", "type": "BGP", "state": 0.0, "prefix": "192.0.2.0/24", "check_frequency": "15"})
	if m.Type != "BGP" || m.Target != "192.0.2.0/24" || m.Frequency != 15 || m.State != "active" {
		t.Errorf("%+v", m)
	}
}

func TestParseMonitors(t *testing.T) {
	ms, err := ParseMonitors(fixture(t, "monitors.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Monitor{
		{ID: "726000000002101", Name: "DNS", Type: "DNS", State: "active", Target: "site24x7.com", Frequency: 5},
		{ID: "726000000002460", Name: "FTP", Type: "PORT_FTP", State: "active", Target: "site24x7.com", Frequency: 5},
	}
	if !reflect.DeepEqual(ms, want) {
		t.Errorf("got %+v", ms)
	}
}

func TestParseGroupsDedupesMonitorIDs(t *testing.T) {
	gs, err := ParseGroups(fixture(t, "monitor_groups.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 1 || gs[0].MonitorCount != 2 || gs[0].Name != "Group1" || gs[0].MonitorIDs != nil {
		t.Errorf("list should carry the count, not the IDs: %+v", gs)
	}
	var rec map[string]any
	_ = json.Unmarshal(fixture(t, "monitor_groups.json"), &[]any{&rec})
	if g := GroupFrom(rec); !reflect.DeepEqual(g.MonitorIDs, []string{"726000000002464", "726000000002466"}) {
		t.Errorf("get should dedupe IDs: %+v", g.MonitorIDs)
	}
}

func TestValueFormatting(t *testing.T) {
	cases := []struct {
		v    any
		unit string
		want string
	}{
		{856.0, "ms", "856 ms"}, {"-", "ms", ""}, {nil, "", ""}, {12.5, "%", "12.5%"}, {"OK", "", "OK"}, {366.0, "Count", "366"},
	}
	for _, c := range cases {
		if got := value(c.v, c.unit); got != c.want {
			t.Errorf("value(%v,%q)=%q want %q", c.v, c.unit, got, c.want)
		}
	}
}

// TestRecordedFixturesParse runs the scrubbed real-account recordings (if
// present) through the parsers: real shapes differ from the docs' samples.
func TestRecordedFixturesParse(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "fixtures", "recorded")
	read := func(name string) json.RawMessage {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Skipf("no recorded fixtures: %v", err)
		}
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(b, &env); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return env.Data
	}
	counts, err := ParseCounts(read("status_count.json"))
	if err != nil || counts.Total == 0 {
		t.Fatalf("counts %+v %v", counts, err)
	}
	cs, err := ParseCurrentStatus(read("current_status.json"))
	if err != nil || len(cs.Monitors) == 0 {
		t.Fatalf("current status: %d monitors, %v", len(cs.Monitors), err)
	}
	for _, m := range cs.Monitors {
		if m.ID == "" || m.Name == "" || m.Type == "" || strings.HasPrefix(m.Status, "unknown") {
			t.Errorf("incomplete monitor status %+v", m)
		}
	}
	ms, err := ParseMonitors(read("monitors.json"))
	if err != nil || len(ms) != counts.Total {
		t.Fatalf("monitors: %d (counts say %d), %v", len(ms), counts.Total, err)
	}
	for _, m := range ms {
		if m.ID == "" || m.Name == "" || m.Type == "" || (m.State != "active" && m.State != "suspended") {
			t.Errorf("incomplete monitor %+v", m)
		}
	}
	gs, err := ParseGroups(read("monitor_groups.json"))
	if err != nil || len(gs) == 0 {
		t.Fatalf("groups %v %v", gs, err)
	}
	var rec map[string]any
	_ = json.Unmarshal(read("current_status_monitor.json"), &rec)
	if one := MonitorStatusFrom(rec); one.ID == "" || len(one.Locations) == 0 {
		t.Errorf("one monitor %+v", one)
	}

	av, err := ParseAvailability(read("report_availability.json"))
	if err != nil || av.Report.MonitorID == "" || av.Report.From == "" {
		t.Errorf("availability %+v %v", av, err)
	}
	av, err = ParseAvailability(read("report_availability_summary.json"))
	if err != nil || len(av.Locations) == 0 || av.Locations[0].Location == "" {
		t.Errorf("availability summary %+v %v", av, err)
	}
	perf, err := ParsePerformance(read("report_performance.json"), true)
	if err != nil || len(perf.Metrics) == 0 || perf.Metrics[0].Average == nil {
		t.Errorf("performance %+v %v", perf, err)
	}
	for _, f := range []string{"report_outage.json", "report_alarms.json", "report_alarm_monitor.json"} {
		o, err := ParseOutages(read(f))
		if err != nil || o.Report.Period == "" {
			t.Errorf("%s: %+v %v", f, o, err)
		}
		for _, x := range o.Outages {
			if x.MonitorID == "" || x.Start == "" || strings.HasPrefix(x.Type, "unknown") {
				t.Errorf("%s: incomplete outage %+v", f, x)
			}
		}
	}
	polls, err := ParseLogReport(read("log_report.json"), true)
	if err != nil || len(polls) == 0 || polls[0].Time == "" || polls[0].LocationID == "" {
		t.Errorf("log report %+v %v", polls, err)
	}
}

func TestGroupPolls(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	polls := []PollLog{
		{Time: "t1", Up: true, Location: "A", ResponseMS: f(100)},
		{Time: "t1", Up: true, Location: "B", ResponseMS: f(301)},
		{Time: "t2", Up: false, Location: "A", Reason: "timeout"},
		{Time: "t2", Up: true, Location: "B", ResponseMS: f(50)},
		{Time: "t3", Up: false, LocationID: "9", Reason: "timeout"},
		{Time: "t3", Up: false, Location: "B", Reason: "timeout"},
	}
	g := GroupPolls(polls)
	if len(g) != 3 || g[0].Time != "t3" {
		t.Fatalf("order %v", g)
	}
	if g[0].Status != "down" || g[0].Down != 2 || g[0].DownAt != nil || len(g[0].Reasons) != 1 {
		t.Errorf("t3 %+v", g[0])
	}
	if g[1].Status != "partial" || len(g[1].DownAt) != 1 || g[1].DownAt[0] != "A" || *g[1].ResponseMS != 50 {
		t.Errorf("t2 %+v", g[1])
	}
	if g[2].Status != "up" || *g[2].ResponseMS != 201 || g[2].Locations != 2 {
		t.Errorf("t1 %+v", g[2])
	}
}

func TestParseLocationNamesAndCountsOf(t *testing.T) {
	names, err := ParseLocationNames([]byte(`{"locations":[{"location_id":"1","display_name":"Fremont"}],"onpremise_pollers":[{"location_id":"7","display_name":"Office"}],"mobile_pollers":[]}`))
	if err != nil || names["1"] != "Fremont" || names["7"] != "Office" {
		t.Errorf("%v %v", names, err)
	}
	c := CountsOf([]MonitorStatus{{Status: "up"}, {Status: "down"}, {Status: "down"}, {Status: "suspended"}})
	if c.Total != 4 || c.Up != 1 || c.Down != 2 || c.Suspended != 1 {
		t.Errorf("%+v", c)
	}
}
