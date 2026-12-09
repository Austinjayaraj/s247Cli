package site24x7

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseAndFormatDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"3 days 0 Hrs 0 Mins ": 72 * time.Hour,
		"21 Hrs 53 Mins ":      21*time.Hour + 53*time.Minute,
		"0 Mins 23 Secs":       23 * time.Second,
		"1 Day 1 Hr 1 Min":     25*time.Hour + time.Minute,
	} {
		if got, ok := ParseDuration(in); !ok || got != want {
			t.Errorf("ParseDuration(%q)=%v,%v want %v", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "-", "3", "3 weeks", "x Mins"} {
		if _, ok := ParseDuration(bad); ok {
			t.Errorf("ParseDuration(%q) accepted", bad)
		}
	}
	for d, want := range map[time.Duration]string{
		72 * time.Hour:                "3 days 0 Hrs 0 Mins",
		22*time.Hour + 28*time.Minute: "22 Hrs 28 Mins",
		23 * time.Second:              "0 Mins 23 Secs",
	} {
		if got := FormatDuration(d); got != want {
			t.Errorf("FormatDuration(%v)=%q want %q", d, got, want)
		}
	}
}

// A monitor created 1h32m into a 24h window and down ever since 23s later:
// the case where the API's 2-decimal 0.03% hid that the window was not
// fully monitored. The web UI shows 0.029%.
func TestAvailabilityThreeDecimalsAndNote(t *testing.T) {
	raw := json.RawMessage(`{"info":{"period_name":"Last 24 Hours","start_time":"2026-12-08T14:47:00+0530","end_time":"2026-12-09T14:47:00+0530"},
	 "summary_details":{"availability_duration":"0 Mins 23 Secs","availability_percentage":0.03,"downtime_duration":"22 Hrs 28 Mins ","downtime_percentage":99.97,
	  "maintenance_duration":"0 Mins 0 Secs","maintenance_percentage":0,"unmanaged_duration":"0 Mins 0 Secs","unmanaged_percentage":0,"down_count":1}}`)
	rep, err := ParseAvailability(raw)
	if err != nil {
		t.Fatal(err)
	}
	s := rep.Summary
	if s.AvailabilityPct != 0.028 || s.DowntimePct != 99.972 {
		t.Errorf("pcts %v / %v", s.AvailabilityPct, s.DowntimePct)
	}
	if s.Monitored != "22 Hrs 28 Mins" {
		t.Errorf("monitored %q", s.Monitored)
	}
	if !strings.Contains(s.Note, "22 Hrs 28 Mins monitored out of a 1 day 0 Hrs 0 Mins window") {
		t.Errorf("note %q", s.Note)
	}
}

// The docs sample covers its whole window: no note.
func TestAvailabilityFullWindowHasNoNote(t *testing.T) {
	rep, err := ParseAvailability(fixture(t, "report_availability.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := rep.Summary
	if s.Monitored != "3 days 0 Hrs 0 Mins" || s.Note != "" || s.DowntimePct != 100 {
		t.Errorf("summary %+v", s)
	}
}

// The real recording is of a monitor created about 3 hours before a
// "Last 24 Hours" report: 100% of 3h8m, not of 24h.
func TestAvailabilityRecordedPartialWindow(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "recorded", "report_availability.json"))
	if err != nil {
		t.Skipf("no recorded fixture: %v", err)
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		t.Fatal(err)
	}
	rep, err := ParseAvailability(env.Data)
	if err != nil {
		t.Fatal(err)
	}
	s := rep.Summary
	if s.AvailabilityPct != 100 || s.Monitored != "3 Hrs 8 Mins" {
		t.Errorf("summary %+v", s)
	}
	if !strings.Contains(s.Note, "3 Hrs 8 Mins monitored out of a 1 day 0 Hrs 0 Mins window") {
		t.Errorf("note %q", s.Note)
	}
}
