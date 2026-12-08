// Package timeutil turns friendly time inputs (--period 24h, --from/--to)
// into Site24x7 report period constants.
//
// Source: "REPORT PERIOD CONSTANTS" / "PERIOD AND SUPPORTED GRANULARITIES"
// at https://www.site24x7.com/help/api/ (verified 2026-12-08).
package timeutil

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Period is one Site24x7 report period constant.
type Period struct {
	ID    int    // value sent as ?period=
	Label string // label from the docs
}

// CustomPeriodID is the period constant that requires start_date/end_date.
const CustomPeriodID = 50

// periods maps CLI names to the documented constants.
var periods = map[string]Period{
	"1h":           {0, "Last 1 hour"},
	"24h":          {1, "Last 24 hours"},
	"7d":           {2, "Last 7 Days"},
	"today":        {3, "Today"},
	"yesterday":    {4, "Yesterday"},
	"30d":          {5, "Last 30 Days"},
	"last-month":   {7, "Last Month"},
	"this-year":    {8, "This Year"},
	"this-quarter": {9, "This Quarter"},
	"this-week":    {11, "This Week"},
	"last-week":    {12, "Last Week"},
	"this-month":   {13, "This Month"},
	"6h":           {17, "Last 6 hours"},
	"12h":          {18, "Last 12 hours"},
	"last-quarter": {22, "Last Quarter"},
	"3mo":          {25, "Last 3 Months"},
	"last-poll":    {51, "Last Poll"},
}

// aliases are accepted spellings that resolve to a canonical name above.
var aliases = map[string]string{
	"1hour": "1h", "60m": "1h",
	"1d": "24h", "1day": "24h", "day": "24h",
	"1w": "7d", "week": "7d", "1week": "7d",
	"1mo": "30d", "month": "30d", "30days": "30d",
	"90d": "3mo",
}

// Names returns the canonical period names sorted by period ID, for --help.
func Names() []string {
	out := make([]string, 0, len(periods))
	for k := range periods {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return periods[out[i]].ID < periods[out[j]].ID })
	return out
}

// Lookup resolves a CLI period name (or a raw numeric constant) to a Period.
func Lookup(name string) (Period, error) {
	n := strings.ToLower(strings.TrimSpace(name))
	if a, ok := aliases[n]; ok {
		n = a
	}
	if p, ok := periods[n]; ok {
		return p, nil
	}
	return Period{}, fmt.Errorf("unknown period %q (valid: %s, or use --from/--to)", name, strings.Join(Names(), ", "))
}

// DateLayout is Site24x7's documented date format yyyy-MM-dd'T'HH:mm:ssZZZZ,
// e.g. 2016-06-28T12:00:00+0530.
const DateLayout = "2006-01-02T15:04:05-0700"

// FormatDate renders t in Site24x7's API date format.
func FormatDate(t time.Time) string { return t.Format(DateLayout) }

// ParseTime accepts RFC3339, a plain date (YYYY-MM-DD, local midnight),
// Site24x7's own layout, or a relative duration like "2h" / "3d" meaning
// "that long before now".
func ParseTime(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty time")
	}
	if s == "now" {
		return now, nil
	}
	for _, layout := range []string{time.RFC3339, DateLayout, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, now.Location()); err == nil {
			return t, nil
		}
	}
	if d, err := parseRelative(s); err == nil {
		return now.Add(-d), nil
	}
	return time.Time{}, fmt.Errorf("cannot parse time %q (use RFC3339, YYYY-MM-DD, or a relative value like 2h, 3d)", s)
}

func parseRelative(s string) (time.Duration, error) {
	if strings.HasSuffix(s, "d") {
		var n int
		if _, err := fmt.Sscanf(s, "%dd", &n); err == nil && n >= 0 {
			return time.Duration(n) * 24 * time.Hour, nil
		}
	}
	if strings.HasSuffix(s, "w") {
		var n int
		if _, err := fmt.Sscanf(s, "%dw", &n); err == nil && n >= 0 {
			return time.Duration(n) * 7 * 24 * time.Hour, nil
		}
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("bad duration")
	}
	return d, nil
}

// Window is the resolved time selection for a report call.
type Window struct {
	Period Period
	From   time.Time // set only for the custom period
	To     time.Time
}

// Query returns the query parameters Site24x7 expects for this window.
func (w Window) Query() map[string]string {
	q := map[string]string{"period": fmt.Sprint(w.Period.ID)}
	if w.Period.ID == CustomPeriodID {
		q["start_date"] = FormatDate(w.From)
		q["end_date"] = FormatDate(w.To)
	}
	return q
}

// Resolve picks a window from --period / --from / --to. --from/--to win over
// --period; --to defaults to now; an empty input uses def.
func Resolve(period, from, to, def string, now time.Time) (Window, error) {
	if from != "" || to != "" {
		if from == "" {
			return Window{}, fmt.Errorf("--to requires --from")
		}
		f, err := ParseTime(from, now)
		if err != nil {
			return Window{}, fmt.Errorf("--from: %w", err)
		}
		t := now
		if to != "" {
			if t, err = ParseTime(to, now); err != nil {
				return Window{}, fmt.Errorf("--to: %w", err)
			}
		}
		if !f.Before(t) {
			return Window{}, fmt.Errorf("--from must be before --to")
		}
		return Window{Period: Period{CustomPeriodID, "Custom Period"}, From: f, To: t}, nil
	}
	if period == "" {
		period = def
	}
	p, err := Lookup(period)
	if err != nil {
		return Window{}, err
	}
	return Window{Period: p}, nil
}
