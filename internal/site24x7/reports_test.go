package site24x7

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseAvailabilityBasic(t *testing.T) {
	rep, err := ParseAvailability(fixture(t, "report_availability.json"))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Report.MonitorID != "113770000025720011" || rep.Report.Type != "URL" || rep.Report.Period != "This Month" {
		t.Errorf("report %+v", rep.Report)
	}
	s := rep.Summary
	if s.DowntimePct != 100 || s.DownCount != 1 || s.Downtime != "3 days 0 Hrs 0 Mins" || s.AlarmCount != nil {
		t.Errorf("summary %+v", s)
	}
	if rep.Locations != nil {
		t.Errorf("basic availability has no locations: %v", rep.Locations)
	}
}

func TestParseAvailabilitySummaryLocationsWorstFirst(t *testing.T) {
	rep, err := ParseAvailability(fixture(t, "report_availability_summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Summary.AlarmCount == nil || *rep.Summary.AlarmCount != 229 || rep.Summary.AvailabilityPct != 93.367 || rep.Summary.Note != "" {
		t.Errorf("summary %+v", rep.Summary)
	}
	if len(rep.Locations) != 2 || rep.Locations[0].Location != "Dallas - US" || rep.Locations[0].AvailabilityPct != 93.342 || rep.Locations[1].AvailabilityPct != 93.36 {
		t.Errorf("locations %+v", rep.Locations)
	}
	if rep.Locations[0].LastDown != "2017-05-12T01:09:32+0530" {
		t.Errorf("last_down %q", rep.Locations[0].LastDown)
	}
}

func TestParsePerformance(t *testing.T) {
	raw := fixture(t, "report_performance.json")
	rep, err := ParsePerformance(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Aggregation != "Average" || len(rep.Metrics) != 1 {
		t.Fatalf("report %+v", rep)
	}
	m := rep.Metrics[0]
	if m.Key != "RESPONSETIME" || m.Unit != "ms" || m.Location != "113770000000073133" ||
		*m.Average != 1868 || *m.Min != 1780 || *m.Max != 1895 || *m.P95 != 1895 || m.Points != nil {
		t.Errorf("metric %+v", m)
	}
	rep, _ = ParsePerformance(raw, true)
	if len(rep.Metrics[0].Points) != 3 || rep.Metrics[0].Points[0][0] != "2016-02-01T00:00:00-0800" {
		t.Errorf("points %v", rep.Metrics[0].Points)
	}
	// Live: location "0" is the aggregate; i18n units are dropped.
	live := json.RawMessage(`{"info":{},"table_data":{"0":{"X":{"title":"Page Load Time","unit":"reports.x.y","average":"5","min":"-"}}}}`)
	rep, _ = ParsePerformance(live, false)
	m = rep.Metrics[0]
	if m.Location != "all" || m.Unit != "" || *m.Average != 5 || m.Min != nil {
		t.Errorf("live metric %+v", m)
	}
}

func TestParseOutagesAndAlarms(t *testing.T) {
	rep, err := ParseOutages(fixture(t, "report_outage.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Outages) != 1 || rep.Summary == nil || rep.Summary.DownCount != 1 {
		t.Fatalf("outage report %+v", rep)
	}
	o := rep.Outages[0]
	if o.Type != "down" || o.Monitor != "FEB18-3" || o.MonitorID != "113770000021689043" || o.Duration != "15 Hrs 20 Mins" {
		t.Errorf("outage %+v", o)
	}

	rep, _ = ParseOutages(fixture(t, "report_alarm_monitor.json"))
	if len(rep.Outages) != 3 || rep.Outages[0].Start != "2016-04-18T19:42:08+0530" || rep.Outages[1].Type != "maintenance" {
		t.Errorf("alarms newest first with types: %+v", rep.Outages)
	}

	rep, _ = ParseOutages(fixture(t, "report_alarms.json"))
	if len(rep.Outages) != 3 || rep.Summary != nil || rep.Report.MonitorID != "" {
		t.Errorf("all-monitor alarms %+v", rep)
	}
	if OutageTypeName(42) != "unknown(42)" {
		t.Error(OutageTypeName(42))
	}
	b, _ := json.Marshal(rep)
	if strings.Contains(string(b), "screenshot") || strings.Contains(string(b), "rca") {
		t.Errorf("screenshots/RCA should be dropped: %s", b)
	}
}

func TestParseLogReportObjectArrayAndLiveSpelling(t *testing.T) {
	one, err := ParseLogReport(fixture(t, "log_report_date.json"), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(one) != 1 || !one[0].Up || one[0].Time != "2015-01-11T12:00:00-0700" || *one[0].ResponseMS != 951 || one[0].Code != "200" || one[0].Metrics != nil {
		t.Errorf("date report %+v", one)
	}
	many, _ := ParseLogReport(fixture(t, "log_report_period.json"), true)
	if len(many) != 2 || many[0].Time != "2015-01-11T12:05:00-0700" {
		t.Fatalf("period report newest first: %+v", many)
	}
	if many[0].Metrics["dns_time"] != "11" || many[0].Metrics["resolved_ip"] != "" {
		t.Errorf("metrics %v (noise like resolved_ip must be dropped)", many[0].Metrics)
	}
	live, _ := ParseLogReport(json.RawMessage(`{"report":[{"collection_time":"t1","availability":"0","reason":"-","response_code":"-"}]}`), false)
	if live[0].Time != "t1" || live[0].Up || live[0].Reason != "" || live[0].Code != "" {
		t.Errorf("live %+v", live)
	}
	empty, _ := ParseLogReport(json.RawMessage(`{"report":null}`), false)
	if len(empty) != 0 {
		t.Errorf("empty %v", empty)
	}
}

// Shape from a live /applog/search call (values made up).
const logSearchSample = `{"ErrorCode":"0","numFound":2,"_numFound":2,"docs":[
 {"_zl_timestamp":"1796728096010","_zlf__zl_logtype":"s247oneindex","severity":"Location.Up",
  "sourcename":"monitor-1","monitorid":"1000000000000000001","message":" Status Cleared - Seoul - SK "},
 {"_zl_timestamp":1796728000000,"severity":"Down","message":"Down"}]}`

func TestParseLogSearch(t *testing.T) {
	res, err := ParseLogSearch(json.RawMessage(logSearchSample))
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 2 || len(res.Entries) != 2 || len(res.Raw) != 2 {
		t.Fatalf("%+v", res)
	}
	e := res.Entries[0]
	if e.Time != "2026-12-08T11:08:16Z" || e.Severity != "Location.Up" || e.Source != "monitor-1" ||
		e.MonitorID != "1000000000000000001" || e.Message != "Status Cleared - Seoul - SK" || e.LogType != "s247oneindex" {
		t.Errorf("entry %+v", e)
	}
	none, err := ParseLogSearch(json.RawMessage(`{"ErrorCode":"1701"}`))
	if err != nil || none.Total != 0 || none.Entries == nil {
		t.Errorf("1701 should be no results: %+v %v", none, err)
	}
	if _, err := ParseLogSearch(json.RawMessage(`{"ErrorCode":"1500"}`)); err == nil {
		t.Error("other error codes must fail")
	}
}
