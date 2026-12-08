package site24x7

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
)

// ParseLocationNames reads GET /location_template data into a map from
// location_id to display name. It covers global locations and the
// account's on-premise and mobile pollers.
func ParseLocationNames(raw json.RawMessage) (map[string]string, error) {
	var d map[string][]record
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("location template: %w", err)
	}
	names := map[string]string{}
	for _, list := range d {
		for _, l := range list {
			if id, name := str(l["location_id"]), str(l["display_name"]); id != "" && name != "" {
				names[id] = name
			}
		}
	}
	return names, nil
}

// NameLocations sets Location on each poll from names, falling back to the
// location ID, and clears LocationID so each row carries one of the two.
func NameLocations(polls []PollLog, names map[string]string) {
	for i := range polls {
		if n := names[polls[i].LocationID]; n != "" {
			polls[i].Location = n
			polls[i].LocationID = ""
		}
	}
}

// PollGroup is one poll time across all the locations that checked then.
type PollGroup struct {
	Time       string   `json:"time" yaml:"time"`
	Status     string   `json:"status" yaml:"status"` // up, down, or partial (some locations down)
	Locations  int      `json:"locations" yaml:"locations"`
	Down       int      `json:"down" yaml:"down"`
	DownAt     []string `json:"down_at,omitempty" yaml:"down_at,omitempty"` // only when partial
	ResponseMS *float64 `json:"response_ms,omitempty" yaml:"response_ms,omitempty"`
	Reasons    []string `json:"reasons,omitempty" yaml:"reasons,omitempty"`
}

// PollGroupColumns is the table column order for grouped polls.
var PollGroupColumns = []string{"time", "status", "locations", "down", "down_at", "response_ms", "reasons"}

// GroupPolls folds per-location polls (named with NameLocations) into one
// row per poll time, newest first. response_ms is the mean over locations
// that reported one; reasons are distinct, in first-seen order.
func GroupPolls(polls []PollLog) []PollGroup {
	byTime := map[string]*PollGroup{}
	sums := map[string][2]float64{}
	var order []string
	for _, p := range polls {
		g, ok := byTime[p.Time]
		if !ok {
			g = &PollGroup{Time: p.Time}
			byTime[p.Time] = g
			order = append(order, p.Time)
		}
		g.Locations++
		if !p.Up {
			g.Down++
			name := p.Location
			if name == "" {
				name = p.LocationID
			}
			g.DownAt = append(g.DownAt, name)
		}
		if p.ResponseMS != nil {
			s := sums[p.Time]
			sums[p.Time] = [2]float64{s[0] + *p.ResponseMS, s[1] + 1}
		}
		if p.Reason != "" && !contains(g.Reasons, p.Reason) {
			g.Reasons = append(g.Reasons, p.Reason)
		}
	}
	out := make([]PollGroup, 0, len(order))
	for _, t := range order {
		g := byTime[t]
		switch g.Down {
		case 0:
			g.Status = "up"
		case g.Locations:
			g.Status = "down"
			g.DownAt = nil // every location: the count says it
		default:
			g.Status = "partial"
		}
		if s := sums[t]; s[1] > 0 {
			avg := math.Round(s[0] / s[1])
			g.ResponseMS = &avg
		}
		out = append(out, *g)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time > out[j].Time })
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
