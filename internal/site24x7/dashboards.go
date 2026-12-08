package site24x7

import "strings"

// Dashboard is the compact form of an Operations Dashboard
// (GET /dashboard_views). The share links (permalink, embed_code) are left
// out on purpose: anyone holding them can view the dashboard. --full keeps
// them.
type Dashboard struct {
	ID               string   `json:"id" yaml:"id"`
	Name             string   `json:"name" yaml:"name"`
	Selection        string   `json:"selection" yaml:"selection"`
	MonitorGroupIDs  []string `json:"monitor_group_ids,omitempty" yaml:"monitor_group_ids,omitempty"`
	MonitorIDs       []string `json:"monitor_ids,omitempty" yaml:"monitor_ids,omitempty"`
	SubgroupMonitors *bool    `json:"subgroup_monitors,omitempty" yaml:"subgroup_monitors,omitempty"`
	Layout           int      `json:"layout,omitempty" yaml:"layout,omitempty"`
}

// DashboardColumns is the table column order for Dashboard lists.
var DashboardColumns = []string{"id", "name", "selection", "monitor_group_ids", "monitor_ids"}

// selectionNames maps selection_type (API docs: All Monitors 0, Monitor
// Groups 1, Monitors 2).
var selectionNames = map[int]string{0: "all_monitors", 1: "monitor_groups", 2: "monitors"}

// DashboardFrom converts one /dashboard_views record.
func DashboardFrom(r record) Dashboard {
	sel := toIntDefault(r["selection_type"], -1)
	name, ok := selectionNames[sel]
	if !ok {
		name = "unknown"
	}
	d := Dashboard{
		ID:         str(r["dashboard_viewid"]),
		Name:       str(r["display_name"]),
		Selection:  name,
		MonitorIDs: uniq(strs(r["monitors"])),
		Layout:     toInt(r["layout_type"]),
	}
	// monitor_groups is documented as a string; accept an array too.
	if arr := strs(r["monitor_groups"]); arr != nil {
		d.MonitorGroupIDs = uniq(arr)
	} else if s := str(r["monitor_groups"]); s != "" {
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				d.MonitorGroupIDs = append(d.MonitorGroupIDs, p)
			}
		}
	}
	if b, ok := r["subgroup_monitors"].(bool); ok {
		d.SubgroupMonitors = &b
	}
	return d
}
