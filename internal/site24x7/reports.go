package site24x7

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Report shapes are documented in testdata/docs/m3_endpoints.md.

// ReportInfo identifies what a report covers.
type ReportInfo struct {
	MonitorID string `json:"monitor_id,omitempty" yaml:"monitor_id,omitempty"`
	Monitor   string `json:"monitor,omitempty" yaml:"monitor,omitempty"`
	Type      string `json:"type,omitempty" yaml:"type,omitempty"`
	Period    string `json:"period" yaml:"period"`
	From      string `json:"from" yaml:"from"`
	To        string `json:"to" yaml:"to"`
}

func reportInfo(r record) ReportInfo {
	return ReportInfo{
		MonitorID: str(r["resource_id"]),
		Monitor:   str(r["resource_name"]),
		Type:      str(r["monitor_type"]),
		Period:    str(r["period_name"]),
		From:      str(r["start_time"]),
		To:        str(r["end_time"]),
	}
}

// Availability is the compact availability summary.
type Availability struct {
	AvailabilityPct float64 `json:"availability_pct" yaml:"availability_pct"`
	DowntimePct     float64 `json:"downtime_pct" yaml:"downtime_pct"`
	MaintenancePct  float64 `json:"maintenance_pct" yaml:"maintenance_pct"`
	UnmanagedPct    float64 `json:"unmanaged_pct" yaml:"unmanaged_pct"`
	DownCount       int     `json:"down_count" yaml:"down_count"`
	AlarmCount      *int    `json:"alarm_count,omitempty" yaml:"alarm_count,omitempty"`
	Downtime        string  `json:"downtime" yaml:"downtime"`
	MTTR            string  `json:"mttr" yaml:"mttr"`
	MTBF            string  `json:"mtbf" yaml:"mtbf"`
	// Monitored is the time Site24x7 counted: up + down + maintenance.
	// availability_pct, downtime_pct and maintenance_pct are shares of it,
	// not of the whole window; unmanaged (suspended) time is left out.
	Monitored string `json:"monitored,omitempty" yaml:"monitored,omitempty"`
	// Note explains percentages when Monitored is shorter than the window.
	Note string `json:"note,omitempty" yaml:"note,omitempty"`

	monitored time.Duration
}

func availabilityFrom(r record) Availability {
	a := Availability{
		AvailabilityPct: toFloat(r["availability_percentage"]),
		DowntimePct:     toFloat(r["downtime_percentage"]),
		MaintenancePct:  toFloat(r["maintenance_percentage"]),
		UnmanagedPct:    toFloat(r["unmanaged_percentage"]),
		DownCount:       toInt(r["down_count"]),
		Downtime:        strings.TrimSpace(str(r["downtime_duration"])),
		MTTR:            strings.TrimSpace(str(r["mttr"])),
		MTBF:            strings.TrimSpace(str(r["mtbf"])),
	}
	a.UnmanagedPct = round3(a.UnmanagedPct)
	if total, shares, ok := durationShares(r); ok {
		a.AvailabilityPct, a.DowntimePct, a.MaintenancePct = shares[0], shares[1], shares[2]
		a.Monitored, a.monitored = FormatDuration(total), total
	} else {
		a.AvailabilityPct, a.DowntimePct, a.MaintenancePct = round3(a.AvailabilityPct), round3(a.DowntimePct), round3(a.MaintenancePct)
	}
	if _, ok := r["alarm_count"]; ok {
		n := toInt(r["alarm_count"])
		a.AlarmCount = &n
	}
	return a
}

// LocationAvailability is availability from one location.
type LocationAvailability struct {
	Location        string  `json:"location" yaml:"location"`
	AvailabilityPct float64 `json:"availability_pct" yaml:"availability_pct"`
	DownCount       int     `json:"down_count" yaml:"down_count"`
	Downtime        string  `json:"downtime" yaml:"downtime"`
	LastDown        string  `json:"last_down,omitempty" yaml:"last_down,omitempty"`
}

// AvailabilityReport is the output of "reports availability".
type AvailabilityReport struct {
	Report    ReportInfo             `json:"report" yaml:"report"`
	Summary   Availability           `json:"summary" yaml:"summary"`
	Locations []LocationAvailability `json:"locations,omitempty" yaml:"locations,omitempty"`
}

// ParseAvailability reads /availability/monitor/{id} or
// /reports/availability_summary/{id} data.
func ParseAvailability(raw json.RawMessage) (AvailabilityReport, error) {
	var d struct {
		Info    record   `json:"info"`
		Summary record   `json:"summary_details"`
		Details []record `json:"availability_details"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return AvailabilityReport{}, fmt.Errorf("availability: %w", err)
	}
	rep := AvailabilityReport{Report: reportInfo(d.Info), Summary: availabilityFrom(d.Summary)}
	rep.Summary.Note = coverageNote(rep.Report, str(d.Info["generated_time"]), rep.Summary.monitored)
	for _, l := range d.Details {
		pct := round3(toFloat(l["availability_percentage"]))
		if _, shares, ok := durationShares(l); ok {
			pct = shares[0]
		}
		rep.Locations = append(rep.Locations, LocationAvailability{
			Location:        str(l["name"]),
			AvailabilityPct: pct,
			DownCount:       toInt(l["down_count"]),
			Downtime:        strings.TrimSpace(str(l["downtime_duration"])),
			LastDown:        str(l["last_down"]),
		})
	}
	sort.SliceStable(rep.Locations, func(i, j int) bool {
		return rep.Locations[i].AvailabilityPct < rep.Locations[j].AvailabilityPct
	})
	return rep, nil
}

// Metric is one performance metric's aggregates.
type Metric struct {
	Location string   `json:"location" yaml:"location"`
	Metric   string   `json:"metric" yaml:"metric"`
	Key      string   `json:"key" yaml:"key"`
	Unit     string   `json:"unit,omitempty" yaml:"unit,omitempty"`
	Average  *float64 `json:"avg" yaml:"avg"`
	Min      *float64 `json:"min" yaml:"min"`
	Max      *float64 `json:"max" yaml:"max"`
	P95      *float64 `json:"p95,omitempty" yaml:"p95,omitempty"`
	Points   [][2]any `json:"points,omitempty" yaml:"points,omitempty"` // [time, value]
}

// PerformanceReport is the output of "reports performance".
type PerformanceReport struct {
	Report      ReportInfo `json:"report" yaml:"report"`
	Aggregation string     `json:"aggregation,omitempty" yaml:"aggregation,omitempty"`
	Metrics     []Metric   `json:"metrics" yaml:"metrics"`
}

// ParsePerformance reads /reports/performance/{id} data. withPoints keeps
// each metric's time series as [time, value] pairs.
func ParsePerformance(raw json.RawMessage, withPoints bool) (PerformanceReport, error) {
	var d struct {
		Info  record                    `json:"info"`
		Table map[string]map[string]any `json:"table_data"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return PerformanceReport{}, fmt.Errorf("performance: %w", err)
	}
	rep := PerformanceReport{Report: reportInfo(d.Info), Aggregation: str(d.Info["metric_aggregation_name"]), Metrics: []Metric{}}
	locs := make([]string, 0, len(d.Table))
	for l := range d.Table {
		locs = append(locs, l)
	}
	sort.Strings(locs)
	for _, loc := range locs {
		keys := make([]string, 0, len(d.Table[loc]))
		for k := range d.Table[loc] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			m, ok := d.Table[loc][k].(map[string]any)
			if !ok {
				continue
			}
			name := loc
			if loc == "0" {
				name = "all"
			}
			unit := str(m["base_unit"])
			if unit == "" {
				unit = str(m["unit"])
			}
			met := Metric{
				Location: name, Metric: str(m["title"]), Key: k, Unit: cleanUnit(unit),
				Average: optFloat(m["average"]), Min: optFloat(m["min"]), Max: optFloat(m["max"]),
				P95: optFloat(m["95_percentile"]),
			}
			if withPoints {
				if pts, ok := m["chart_data"].([]any); ok {
					for _, p := range pts {
						if pair, ok := p.([]any); ok && len(pair) >= 2 {
							met.Points = append(met.Points, [2]any{pair[0], pair[1]})
						}
					}
				}
			}
			rep.Metrics = append(rep.Metrics, met)
		}
	}
	return rep, nil
}

// cleanUnit turns i18n keys like "alerts.time.milliseconds" into "ms".
func cleanUnit(u string) string {
	switch strings.ToLower(u) {
	case "alerts.time.milliseconds":
		return "ms"
	}
	if strings.Contains(u, ".") && !strings.Contains(u, " ") {
		return "" // unknown i18n key: better nothing than noise
	}
	return u
}

// Outage types (Outage and Alarms Type Constants).
var outageTypes = map[int]string{0: "down", 2: "trouble", 3: "critical", 7: "maintenance"}

// OutageTypeName returns the CLI name for an outage/alarm type.
func OutageTypeName(id int) string {
	if n, ok := outageTypes[id]; ok {
		return n
	}
	return "unknown(" + strconv.Itoa(id) + ")"
}

// Outage is one outage or alarm.
type Outage struct {
	ID        string `json:"id" yaml:"id"`
	MonitorID string `json:"monitor_id" yaml:"monitor_id"`
	Monitor   string `json:"monitor" yaml:"monitor"`
	Type      string `json:"type" yaml:"type"`
	Start     string `json:"start" yaml:"start"`
	End       string `json:"end,omitempty" yaml:"end,omitempty"`
	Duration  string `json:"duration,omitempty" yaml:"duration,omitempty"`
	Reason    string `json:"reason,omitempty" yaml:"reason,omitempty"`
	Comment   string `json:"comment,omitempty" yaml:"comment,omitempty"`
}

// OutageColumns is the table column order for outages.
var OutageColumns = []string{"monitor", "type", "start", "end", "duration", "reason"}

// OutageReport is the output of "reports outages" and "reports alarms".
type OutageReport struct {
	Report  ReportInfo    `json:"report" yaml:"report"`
	Summary *Availability `json:"summary,omitempty" yaml:"summary,omitempty"`
	Outages []Outage      `json:"outages" yaml:"outages"`
}

// ParseOutages reads /reports/outage/{id} and /reports/alarm[/{id}] data,
// newest first. Screenshot URLs and RCA file paths are dropped.
func ParseOutages(raw json.RawMessage) (OutageReport, error) {
	var d struct {
		Info    record   `json:"info"`
		Summary record   `json:"summary_details"`
		Details []record `json:"outage_details"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return OutageReport{}, fmt.Errorf("outages: %w", err)
	}
	rep := OutageReport{Report: reportInfo(d.Info), Outages: []Outage{}}
	if d.Summary != nil {
		a := availabilityFrom(d.Summary)
		rep.Summary = &a
	}
	for _, m := range d.Details {
		os, _ := m["outages"].([]any)
		for _, o := range os {
			r, ok := o.(map[string]any)
			if !ok {
				continue
			}
			comment := strings.TrimSpace(str(r["latest_comment"]))
			if comment == "-" {
				comment = ""
			}
			rep.Outages = append(rep.Outages, Outage{
				ID:        str(r["outage_id"]),
				MonitorID: str(m["monitor_id"]),
				Monitor:   str(m["display_name"]),
				Type:      OutageTypeName(toIntDefault(r["type"], -1)),
				Start:     str(r["start_time"]),
				End:       str(r["end_time"]),
				Duration:  strings.TrimSpace(str(r["duration"])),
				Reason:    strings.TrimSpace(str(r["reason"])),
				Comment:   comment,
			})
		}
	}
	sort.SliceStable(rep.Outages, func(i, j int) bool { return rep.Outages[i].Start > rep.Outages[j].Start })
	return rep, nil
}

// PollLog is one poll from a monitor log report.
type PollLog struct {
	Time       string            `json:"time" yaml:"time"`
	Up         bool              `json:"up" yaml:"up"`
	Location   string            `json:"location,omitempty" yaml:"location,omitempty"`       // name, when known
	LocationID string            `json:"location_id,omitempty" yaml:"location_id,omitempty"` // only when the name is unknown
	ResponseMS *float64          `json:"response_ms,omitempty" yaml:"response_ms,omitempty"`
	Code       string            `json:"response_code,omitempty" yaml:"response_code,omitempty"`
	Reason     string            `json:"reason,omitempty" yaml:"reason,omitempty"`
	Metrics    map[string]string `json:"metrics,omitempty" yaml:"metrics,omitempty"`
}

// PollColumns is the table column order for poll logs.
var PollColumns = []string{"time", "up", "location", "location_id", "response_ms", "response_code", "reason"}

// pollCore are the keys PollLog lifts out; everything else measured goes
// to Metrics when the caller asks for it.
var pollCore = map[string]bool{
	"collection_time": true, "collectiontime": true, "availability": true, "location_id": true,
	"response_time": true, "response_code": true, "reason": true,
	// Internal/noisy fields seen live.
	"ct": true, "locIp": true, "data_collection_type": true, "nameserver": true, "resolved_ip": true,
}

// ParseLogReport reads /reports/log_reports/{id} data (report is an object
// for a single poll or an array), newest first. withMetrics keeps the other
// per-poll measurements (dns_time, ssl_time, ...).
func ParseLogReport(raw json.RawMessage, withMetrics bool) ([]PollLog, error) {
	var d struct {
		Report json.RawMessage `json:"report"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("log report: %w", err)
	}
	var rows []record
	if len(d.Report) > 0 && d.Report[0] == '{' {
		var one record
		if err := json.Unmarshal(d.Report, &one); err != nil {
			return nil, fmt.Errorf("log report: %w", err)
		}
		rows = []record{one}
	} else if len(d.Report) > 0 && string(d.Report) != "null" {
		if err := json.Unmarshal(d.Report, &rows); err != nil {
			return nil, fmt.Errorf("log report: %w", err)
		}
	}
	out := make([]PollLog, 0, len(rows))
	for _, r := range rows {
		t := str(r["collection_time"])
		if t == "" {
			t = str(r["collectiontime"]) // docs spelling
		}
		reason := strings.TrimSpace(str(r["reason"]))
		if reason == "-" {
			reason = ""
		}
		code := str(r["response_code"])
		if code == "-" {
			code = ""
		}
		p := PollLog{
			Time: t, Up: str(r["availability"]) == "1", LocationID: str(r["location_id"]),
			ResponseMS: optFloat(r["response_time"]), Code: code, Reason: reason,
		}
		if withMetrics {
			p.Metrics = map[string]string{}
			for k, v := range r {
				if pollCore[k] {
					continue
				}
				if s := str(v); s != "" && s != "-" {
					p.Metrics[k] = s
				}
			}
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time > out[j].Time })
	return out, nil
}

func toFloat(v any) float64 {
	if f := optFloat(v); f != nil {
		return *f
	}
	return 0
}

// optFloat parses numbers and numeric strings; "-", "" and nil give nil.
func optFloat(v any) *float64 {
	switch x := v.(type) {
	case float64:
		return &x
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err == nil {
			return &f
		}
	}
	return nil
}

// LogEntry is one AppLogs search hit.
type LogEntry struct {
	Time      string `json:"time" yaml:"time"`
	LogType   string `json:"log_type,omitempty" yaml:"log_type,omitempty"`
	Severity  string `json:"severity,omitempty" yaml:"severity,omitempty"`
	Source    string `json:"source,omitempty" yaml:"source,omitempty"`
	MonitorID string `json:"monitor_id,omitempty" yaml:"monitor_id,omitempty"`
	Message   string `json:"message" yaml:"message"`
}

// LogEntryColumns is the table column order for log entries.
var LogEntryColumns = []string{"time", "severity", "source", "message"}

// logSearchNoResults is the ErrorCode seen live for windows with no matching
// logs. Inferred from live calls; Site24x7 does not document AppLogs codes.
const logSearchNoResults = "1701"

// LogSearch is the parsed /applog/search response.
type LogSearch struct {
	Total   int              `json:"total" yaml:"total"`
	Entries []LogEntry       `json:"entries" yaml:"entries"`
	Raw     []map[string]any `json:"-" yaml:"-"`
}

// ParseLogSearch reads /applog/search data. A non-zero ErrorCode is an error.
func ParseLogSearch(raw json.RawMessage) (LogSearch, error) {
	var d struct {
		ErrorCode any              `json:"ErrorCode"`
		NumFound  any              `json:"numFound"`
		NumFound2 any              `json:"_numFound"`
		Docs      []map[string]any `json:"docs"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return LogSearch{}, fmt.Errorf("log search: %w", err)
	}
	if str(d.ErrorCode) == logSearchNoResults {
		return LogSearch{Entries: []LogEntry{}}, nil
	}
	if c := str(d.ErrorCode); c != "" && c != "0" {
		return LogSearch{}, fmt.Errorf("log search failed (ErrorCode %s)", c)
	}
	total := toIntDefault(d.NumFound, -1)
	if total < 0 {
		total = toIntDefault(d.NumFound2, len(d.Docs))
	}
	out := LogSearch{Total: total, Entries: make([]LogEntry, 0, len(d.Docs)), Raw: d.Docs}
	for _, doc := range d.Docs {
		e := LogEntry{
			LogType:   str(doc["_zlf__zl_logtype"]),
			Severity:  str(doc["severity"]),
			Source:    str(doc["sourcename"]),
			MonitorID: str(doc["monitorid"]),
			Message:   strings.TrimSpace(str(doc["message"])),
		}
		if ms := optFloat(doc["_zl_timestamp"]); ms != nil {
			e.Time = time.UnixMilli(int64(*ms)).UTC().Format(time.RFC3339)
		}
		out.Entries = append(out.Entries, e)
	}
	return out, nil
}

// availabilityKeys are the duration fields behind availability_pct,
// downtime_pct and maintenance_pct. Site24x7 divides by their sum: the docs'
// sample has a location with 91 days unmanaged and still 93.36% available.
var availabilityKeys = [3]string{"availability_duration", "downtime_duration", "maintenance_duration"}

// durationShares recomputes the three percentages from Site24x7's durations,
// to 3 decimals (the API rounds to 2; the web UI shows 3). ok is false when a
// duration is missing or unreadable, or nothing was monitored.
func durationShares(r record) (total time.Duration, shares [3]float64, ok bool) {
	var ds [3]time.Duration
	for i, k := range availabilityKeys {
		d, ok := ParseDuration(str(r[k]))
		if !ok {
			return 0, shares, false
		}
		ds[i] = d
		total += d
	}
	if total <= 0 {
		return 0, shares, false
	}
	for i, d := range ds {
		shares[i] = round3(float64(d) / float64(total) * 100)
	}
	return total, shares, true
}

// coverageGap is how much shorter than the window the monitored time may be
// before a note is added. Durations come rounded down to the minute.
const coverageGap = 5 * time.Minute

// coverageNote says when the percentages cover less than the report window,
// for example because the monitor was created or suspended inside it. A
// window that ends in the future (such as "This Year") counts up to when the
// report was generated.
func coverageNote(info ReportInfo, generated string, monitored time.Duration) string {
	if monitored <= 0 {
		return ""
	}
	from, err1 := time.Parse(dateLayout, info.From)
	to, err2 := time.Parse(dateLayout, info.To)
	if err1 != nil || err2 != nil {
		return ""
	}
	if g, err := time.Parse(dateLayout, generated); err == nil && g.Before(to) {
		to = g
	}
	if !to.After(from) {
		return ""
	}
	window := to.Sub(from)
	if window-monitored <= coverageGap {
		return ""
	}
	return fmt.Sprintf("percentages cover %s monitored out of a %s window; Site24x7 leaves out time the monitor was not monitored (for example before it was created, or while suspended)",
		FormatDuration(monitored), FormatDuration(window))
}

// dateLayout is Site24x7's report date format.
const dateLayout = "2006-01-02T15:04:05-0700"

// ParseDuration reads Site24x7 durations such as "3 days 0 Hrs 0 Mins",
// "21 Hrs 53 Mins" or "0 Mins 23 Secs".
func ParseDuration(s string) (time.Duration, bool) {
	f := strings.Fields(s)
	if len(f) == 0 || len(f)%2 != 0 {
		return 0, false
	}
	var d time.Duration
	for i := 0; i < len(f); i += 2 {
		n, err := strconv.Atoi(f[i])
		if err != nil || n < 0 {
			return 0, false
		}
		var unit time.Duration
		switch strings.TrimSuffix(strings.ToLower(f[i+1]), "s") {
		case "day":
			unit = 24 * time.Hour
		case "hr", "hour":
			unit = time.Hour
		case "min", "minute":
			unit = time.Minute
		case "sec", "second":
			unit = time.Second
		default:
			return 0, false
		}
		d += time.Duration(n) * unit
	}
	return d, true
}

// FormatDuration writes d in Site24x7's style: "2 days 3 Hrs 4 Mins",
// "21 Hrs 53 Mins" or "4 Mins 5 Secs".
func FormatDuration(d time.Duration) string {
	d = d.Round(time.Second)
	days, h := int(d/(24*time.Hour)), int(d%(24*time.Hour)/time.Hour)
	m, sec := int(d%time.Hour/time.Minute), int(d%time.Minute/time.Second)
	switch {
	case days == 1:
		return fmt.Sprintf("1 day %d Hrs %d Mins", h, m)
	case days > 1:
		return fmt.Sprintf("%d days %d Hrs %d Mins", days, h, m)
	case h > 0:
		return fmt.Sprintf("%d Hrs %d Mins", h, m)
	default:
		return fmt.Sprintf("%d Mins %d Secs", m, sec)
	}
}

func round3(f float64) float64 { return math.Round(f*1000) / 1000 }
