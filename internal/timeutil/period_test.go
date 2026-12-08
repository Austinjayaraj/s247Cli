package timeutil

import (
	"testing"
	"time"
)

// Expected IDs and labels copied from "PERIOD AND SUPPORTED GRANULARITIES" and
// the custom/last-poll rows at https://www.site24x7.com/help/api/
// (checked 2026-12-08). One subtest per documented period.
func TestPeriodIDsMatchOfficialDocs(t *testing.T) {
	docs := map[int]string{
		0: "Last 1 hour", 1: "Last 24 hours", 2: "Last 7 Days", 3: "Today",
		4: "Yesterday", 5: "Last 30 Days", 7: "Last Month", 8: "This Year",
		9: "This Quarter", 11: "This Week", 12: "Last Week", 13: "This Month",
		17: "Last 6 hours", 18: "Last 12 hours", 22: "Last Quarter",
		25: "Last 3 Months", 51: "Last Poll",
	}
	seen := map[int]bool{}
	for name, p := range periods {
		t.Run(name, func(t *testing.T) {
			label, ok := docs[p.ID]
			if !ok {
				t.Fatalf("period %q uses undocumented ID %d", name, p.ID)
			}
			if label != p.Label {
				t.Errorf("ID %d: label %q, docs say %q", p.ID, p.Label, label)
			}
		})
		seen[p.ID] = true
	}
	for id, label := range docs {
		if !seen[id] {
			t.Errorf("documented period %d (%s) has no CLI name", id, label)
		}
	}
	if CustomPeriodID != 50 {
		t.Errorf("custom period must be 50 per docs")
	}
}

func TestLookupAliases(t *testing.T) {
	for in, want := range map[string]int{"1d": 1, "WEEK": 2, "90d": 25, " today ": 3} {
		p, err := Lookup(in)
		if err != nil || p.ID != want {
			t.Errorf("%q: got %d err=%v want %d", in, p.ID, err, want)
		}
	}
	if _, err := Lookup("forever"); err == nil {
		t.Error("expected error")
	}
}

func TestFormatDateMatchesDocsExample(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+1800)
	got := FormatDate(time.Date(2016, 6, 28, 12, 0, 0, 0, ist))
	if got != "2016-06-28T12:00:00+0530" { // docs example
		t.Errorf("got %s", got)
	}
}

func TestResolve(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	w, err := Resolve("", "", "", "24h", now)
	if err != nil || w.Period.ID != 1 || w.Query()["period"] != "1" {
		t.Fatalf("default: %+v %v", w, err)
	}

	w, err = Resolve("7d", "2026-12-01", "2026-12-02", "24h", now)
	if err != nil {
		t.Fatal(err)
	}
	q := w.Query()
	if q["period"] != "50" || q["start_date"] != "2026-12-01T00:00:00+0000" || q["end_date"] != "2026-12-02T00:00:00+0000" {
		t.Errorf("custom query: %v", q)
	}

	w, err = Resolve("", "3d", "", "24h", now)
	if err != nil || !w.From.Equal(now.Add(-72*time.Hour)) || !w.To.Equal(now) {
		t.Errorf("relative: %+v %v", w, err)
	}

	for _, bad := range [][3]string{{"", "", "now"}, {"", "now", "1h"}, {"nope", "", ""}} {
		if _, err := Resolve(bad[0], bad[1], bad[2], "24h", now); err == nil {
			t.Errorf("expected error for %v", bad)
		}
	}
}
