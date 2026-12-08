package site24x7

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// The Site24x7 API mixes types freely (IDs as strings, check_frequency as
// "5" or 5, attribute_value as 856 or "-"), so raw records are decoded into
// maps and read with the helpers below.
type record = map[string]any

// Counts is the compact form of GET /monitors/status/count.
type Counts struct {
	Total              int `json:"total" yaml:"total"`
	Up                 int `json:"up" yaml:"up"`
	Down               int `json:"down" yaml:"down"`
	Trouble            int `json:"trouble" yaml:"trouble"`
	Critical           int `json:"critical" yaml:"critical"`
	Maintenance        int `json:"maintenance" yaml:"maintenance"`
	Suspended          int `json:"suspended" yaml:"suspended"`
	Discovery          int `json:"discovery" yaml:"discovery"`
	ConfigurationError int `json:"configuration_error" yaml:"configuration_error"`
}

// ParseCounts reads GET /monitors/status/count data, where each key holds
// {"count":N,...}. It also accepts the flat form current_status returns in
// "monitors_count" ({"up":1,...}).
func ParseCounts(raw json.RawMessage) (Counts, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return Counts{}, fmt.Errorf("status count: %w", err)
	}
	get := func(k string) int {
		switch v := m[k].(type) {
		case map[string]any:
			return toInt(v["count"])
		default:
			return toInt(v)
		}
	}
	return Counts{
		Total: get("total"), Up: get("up"), Down: get("down"), Trouble: get("trouble"),
		Critical: get("critical"), Maintenance: get("maintenance"), Suspended: get("suspended"),
		Discovery: get("discovery"), ConfigurationError: get("configuration_error"),
	}, nil
}

// Location is one location's result for a monitor.
type Location struct {
	Name       string `json:"name" yaml:"name"`
	Status     string `json:"status,omitempty" yaml:"status,omitempty"` // empty: not polled yet
	Value      string `json:"value,omitempty" yaml:"value,omitempty"`
	LastPolled string `json:"last_polled,omitempty" yaml:"last_polled,omitempty"`
}

// MonitorStatus is the compact current status of one monitor.
type MonitorStatus struct {
	ID         string     `json:"id" yaml:"id"`
	Name       string     `json:"name" yaml:"name"`
	Type       string     `json:"type" yaml:"type"`
	Status     string     `json:"status" yaml:"status"`
	Metric     string     `json:"metric,omitempty" yaml:"metric,omitempty"`
	Value      string     `json:"value,omitempty" yaml:"value,omitempty"`
	Reason     string     `json:"reason,omitempty" yaml:"reason,omitempty"`
	Duration   string     `json:"duration,omitempty" yaml:"duration,omitempty"`
	LastPolled string     `json:"last_polled,omitempty" yaml:"last_polled,omitempty"`
	Group      string     `json:"group,omitempty" yaml:"group,omitempty"`
	Tags       []string   `json:"tags,omitempty" yaml:"tags,omitempty"`
	Locations  []Location `json:"locations,omitempty" yaml:"locations,omitempty"`
}

// StatusColumns is the table column order for MonitorStatus lists.
var StatusColumns = []string{"id", "name", "type", "status", "value", "reason", "duration", "last_polled"}

// MonitorStatusFrom converts one current_status monitor record.
func MonitorStatusFrom(r record) MonitorStatus {
	ms := MonitorStatus{
		ID:         str(r["monitor_id"]),
		Name:       str(r["name"]),
		Type:       str(r["monitor_type"]),
		Status:     StatusName(toIntDefault(r["status"], -1)),
		Metric:     str(r["attribute_label"]),
		Value:      value(r["attribute_value"], str(r["unit"])),
		Reason:     strings.TrimSpace(str(r["down_reason"])),
		Duration:   strings.TrimSpace(str(r["duration"])),
		LastPolled: str(r["last_polled_time"]),
		Tags:       strs(r["tags"]),
	}
	// Type-based current status nests the metric in "attributes".
	if ms.Value == "" {
		if attrs, ok := r["attributes"].([]any); ok && len(attrs) > 0 {
			if a, ok := attrs[0].(map[string]any); ok {
				ms.Value = value(a["attribute_value"], str(a["unit"]))
				if ms.Metric == "" {
					ms.Metric = str(a["attribute_key"])
				}
			}
		}
	}
	if ms.Value == "" {
		ms.Metric = ""
	}
	if locs, ok := r["locations"].([]any); ok {
		for _, l := range locs {
			lm, ok := l.(map[string]any)
			if !ok {
				continue
			}
			// A location that has not polled yet has no status (seen live).
			st := ""
			if _, ok := lm["status"]; ok {
				st = StatusName(toIntDefault(lm["status"], -1))
			}
			ms.Locations = append(ms.Locations, Location{
				Name:       str(lm["location_name"]),
				Status:     st,
				Value:      value(lm["attribute_value"], str(r["unit"])),
				LastPolled: str(lm["last_polled_time"]),
			})
		}
	}
	return ms
}

// CurrentStatus is the parsed data of a current_status call.
type CurrentStatus struct {
	Monitors []MonitorStatus
	Counts   *Counts // from "monitors_count", when present
}

// ParseCurrentStatus reads data from /current_status, /current_status/type/X
// or /current_status/group/X. Monitors inside "monitor_groups" are flattened
// and tagged with their group name.
func ParseCurrentStatus(raw json.RawMessage) (CurrentStatus, error) {
	var d struct {
		Monitors      []record        `json:"monitors"`
		MonitorGroups []record        `json:"monitor_groups"`
		Count         json.RawMessage `json:"monitors_count"`
		GroupName     string          `json:"group_name"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return CurrentStatus{}, fmt.Errorf("current status: %w", err)
	}
	var cs CurrentStatus
	seen := map[string]bool{}
	add := func(r record, group string) {
		ms := MonitorStatusFrom(r)
		if ms.ID != "" && seen[ms.ID] {
			return
		}
		seen[ms.ID] = true
		ms.Group = group
		cs.Monitors = append(cs.Monitors, ms)
	}
	for _, r := range d.Monitors {
		add(r, d.GroupName)
	}
	for _, g := range d.MonitorGroups {
		name := str(g["group_name"])
		if ms, ok := g["monitors"].([]any); ok {
			for _, m := range ms {
				if r, ok := m.(map[string]any); ok {
					add(r, name)
				}
			}
		}
	}
	if len(d.Count) > 0 && string(d.Count) != "null" {
		c, err := ParseCounts(d.Count)
		if err == nil {
			cs.Counts = &c
		}
	}
	return cs, nil
}

// GroupStatus is the compact current status of a monitor group.
type GroupStatus struct {
	ID       string          `json:"id" yaml:"id"`
	Name     string          `json:"name" yaml:"name"`
	Status   string          `json:"status" yaml:"status"`
	Monitors []MonitorStatus `json:"monitors" yaml:"monitors"`
}

// ParseGroupStatus reads /current_status/group/{id} data.
func ParseGroupStatus(raw json.RawMessage) (GroupStatus, error) {
	var r record
	if err := json.Unmarshal(raw, &r); err != nil {
		return GroupStatus{}, fmt.Errorf("group status: %w", err)
	}
	cs, err := ParseCurrentStatus(raw)
	if err != nil {
		return GroupStatus{}, err
	}
	g := GroupStatus{
		ID:       str(r["group_id"]),
		Name:     str(r["group_name"]),
		Status:   StatusName(toIntDefault(r["status"], -1)),
		Monitors: cs.Monitors,
	}
	// Group view stays compact: per-location detail is one
	// "s247cli status <monitor_id>" away.
	for i := range g.Monitors {
		g.Monitors[i].Group = ""
		g.Monitors[i].Locations = nil
	}
	if g.Monitors == nil {
		g.Monitors = []MonitorStatus{}
	}
	return g, nil
}

// Monitor is the compact configuration of one monitor.
type Monitor struct {
	ID        string `json:"id" yaml:"id"`
	Name      string `json:"name" yaml:"name"`
	Type      string `json:"type" yaml:"type"`
	State     string `json:"state" yaml:"state"`
	Target    string `json:"target,omitempty" yaml:"target,omitempty"`
	Frequency int    `json:"check_frequency_min,omitempty" yaml:"check_frequency_min,omitempty"`
}

// MonitorColumns is the table column order for Monitor lists.
var MonitorColumns = []string{"id", "name", "type", "state", "target", "check_frequency_min"}

// targetKeys are the per-type fields that say what a monitor checks, in
// preference order.
var targetKeys = []string{"website", "url", "host_name", "hostname", "domain_name", "dns_host", "ip_address", "endpoint", "server", "prefix"}

// MonitorFrom converts one /monitors record.
func MonitorFrom(r record) Monitor {
	m := Monitor{
		ID:        str(r["monitor_id"]),
		Name:      str(r["display_name"]),
		Type:      str(r["type"]),
		State:     StateName(toIntDefault(r["state"], -1)),
		Frequency: toInt(r["check_frequency"]),
	}
	if t := str(r["monitor_type"]); t != "" {
		m.Type = t
	}
	for _, k := range targetKeys {
		if v := str(r[k]); v != "" {
			m.Target = v
			break
		}
	}
	return m
}

// ParseMonitors reads /monitors data (a JSON array).
func ParseMonitors(raw json.RawMessage) ([]Monitor, error) {
	var rs []record
	if err := json.Unmarshal(raw, &rs); err != nil {
		return nil, fmt.Errorf("monitors: %w", err)
	}
	out := make([]Monitor, 0, len(rs))
	for _, r := range rs {
		out = append(out, MonitorFrom(r))
	}
	return out, nil
}

// Group is the compact configuration of a monitor group.
type Group struct {
	ID           string   `json:"id" yaml:"id"`
	Name         string   `json:"name" yaml:"name"`
	Description  string   `json:"description,omitempty" yaml:"description,omitempty"`
	MonitorCount int      `json:"monitor_count" yaml:"monitor_count"`
	MonitorIDs   []string `json:"monitor_ids,omitempty" yaml:"monitor_ids,omitempty"`
	Subgroups    []Group  `json:"subgroups,omitempty" yaml:"subgroups,omitempty"`
}

// GroupColumns is the table column order for Group lists.
var GroupColumns = []string{"id", "name", "monitor_count", "description"}

// GroupFrom converts one /monitor_groups record.
func GroupFrom(r record) Group {
	ids := uniq(strs(r["monitors"]))
	g := Group{
		ID:           str(r["group_id"]),
		Name:         str(r["display_name"]),
		Description:  str(r["description"]),
		MonitorCount: len(ids),
		MonitorIDs:   ids,
	}
	if subs, ok := r["subgroups"].([]any); ok {
		for _, s := range subs {
			if sr, ok := s.(map[string]any); ok {
				g.Subgroups = append(g.Subgroups, GroupFrom(sr))
			}
		}
	}
	return g
}

// ParseGroups reads /monitor_groups data (a JSON array). Lists carry only
// monitor_count; "groups get" returns the IDs.
func ParseGroups(raw json.RawMessage) ([]Group, error) {
	var rs []record
	if err := json.Unmarshal(raw, &rs); err != nil {
		return nil, fmt.Errorf("monitor groups: %w", err)
	}
	out := make([]Group, 0, len(rs))
	for _, r := range rs {
		g := GroupFrom(r)
		dropIDs(&g)
		out = append(out, g)
	}
	return out, nil
}

func dropIDs(g *Group) {
	g.MonitorIDs = nil
	for i := range g.Subgroups {
		dropIDs(&g.Subgroups[i])
	}
}

// --- loose-typing helpers ---

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		return fmt.Sprint(x)
	}
}

func strs(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, a := range arr {
		if s := str(a); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func toInt(v any) int { return toIntDefault(v, 0) }

func toIntDefault(v any, def int) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
			return n
		}
	}
	return def
}

// value formats a metric value with its unit; "-" and empty mean no value.
func value(v any, unit string) string {
	s := strings.TrimSpace(str(v))
	if s == "" || s == "-" {
		return ""
	}
	if unit = strings.TrimSpace(unit); unit != "" && !strings.EqualFold(unit, "count") {
		if unit == "%" {
			return s + "%"
		}
		return s + " " + unit
	}
	return s
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// SortByStatus orders monitors worst first (down, critical, trouble,
// configuration_error, then the rest), then by name.
func SortByStatus(ms []MonitorStatus) {
	rank := map[string]int{"down": 0, "critical": 1, "trouble": 2, "configuration_error": 3}
	r := func(s string) int {
		if v, ok := rank[s]; ok {
			return v
		}
		return 10
	}
	sort.SliceStable(ms, func(i, j int) bool {
		if r(ms[i].Status) != r(ms[j].Status) {
			return r(ms[i].Status) < r(ms[j].Status)
		}
		return strings.ToLower(ms[i].Name) < strings.ToLower(ms[j].Name)
	})
}

// CountsOf tallies monitors by status, for views where the API gives no
// counts (e.g. one monitor type).
func CountsOf(ms []MonitorStatus) Counts {
	c := Counts{Total: len(ms)}
	for _, m := range ms {
		switch m.Status {
		case "up":
			c.Up++
		case "down":
			c.Down++
		case "trouble":
			c.Trouble++
		case "critical":
			c.Critical++
		case "maintenance":
			c.Maintenance++
		case "suspended":
			c.Suspended++
		case "discovery":
			c.Discovery++
		case "configuration_error":
			c.ConfigurationError++
		}
	}
	return c
}
