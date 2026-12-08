package cli

// Live tests call the real Site24x7 API with the stored login. They are
// read-only and skipped unless S247_LIVE_TEST=1. Run:
//
//	S247_LIVE_TEST=1 go test ./internal/cli -run Live -v
//
// With S247_RECORD=1 they also save scrubbed API responses to
// testdata/fixtures/recorded/ for a human to review before committing.

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Austinjayaraj/s247Cli/internal/scrub"
)

const recordedDir = "../../testdata/fixtures/recorded"

func liveRun(t *testing.T, args ...string) (int, map[string]any, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Execute(context.Background(), &Deps{Stdout: &out, Stderr: &errb, IsTTY: func() bool { return false }}, append(args, "-o", "json"))
	var doc map[string]any
	if code == 0 {
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatalf("%v: stdout is not one JSON document: %v\n%s", args, err, out.String())
		}
		if _, ok := doc["data"]; !ok {
			t.Fatalf("%v: no data key: %s", args, out.String())
		}
	}
	return code, doc, errb.String()
}

func TestLiveReadOnly(t *testing.T) {
	if os.Getenv("S247_LIVE_TEST") != "1" {
		t.Skip("set S247_LIVE_TEST=1 to call the real Site24x7 API")
	}
	code, doc, stderr := liveRun(t, "auth", "status", "--verify")
	if code != 0 {
		t.Fatalf("auth status --verify: exit %d %s (log in first)", code, stderr)
	}
	if strings.Contains(stderr+toJSON(doc), "1000.") {
		t.Fatal("output contains something token-shaped")
	}

	for _, args := range [][]string{{"status"}, {"status", "--all"}, {"monitors", "list"}, {"monitors", "groups", "list"}} {
		if code, _, stderr := liveRun(t, args...); code != 0 {
			t.Errorf("%v: exit %d %s", args, code, stderr)
		}
	}

	_, doc, _ = liveRun(t, "monitors", "list", "--limit", "1")
	list, _ := doc["data"].([]any)
	if len(list) == 0 {
		t.Log("account has no monitors; per-monitor checks skipped")
	} else {
		id := list[0].(map[string]any)["id"].(string)
		for _, args := range [][]string{{"status", id}, {"monitors", "get", id}, {"monitors", "get", id, "--full"}} {
			if code, _, stderr := liveRun(t, args...); code != 0 {
				t.Errorf("%v: exit %d %s", args, code, stderr)
			}
		}
		if code, _, _ := liveRun(t, "monitors", "get", "1"); code != 4 && code != 1 {
			t.Errorf("unknown monitor: exit %d, want 4 (or 1 if Site24x7 does not say 404)", code)
		}
	}

	if os.Getenv("S247_RECORD") == "1" {
		record(t, list)
	}
}

// record saves scrubbed raw responses. One Scrubber for all files keeps IDs
// and names consistent across them.
func record(t *testing.T, monitors []any) {
	t.Helper()
	paths := map[string]string{
		"status_count.json":   "/monitors/status/count",
		"current_status.json": "/current_status",
		"monitors.json":       "/monitors",
		"monitor_groups.json": "/monitor_groups",
	}
	if len(monitors) > 0 {
		id := monitors[0].(map[string]any)["id"].(string)
		paths["current_status_monitor.json"] = "/current_status/" + id
		paths["monitor.json"] = "/monitors/" + id
	}
	if err := os.MkdirAll(recordedDir, 0o750); err != nil {
		t.Fatal(err)
	}
	s := scrub.New()
	for name, p := range paths {
		var out, errb bytes.Buffer
		code := Execute(context.Background(), &Deps{Stdout: &out, Stderr: &errb, IsTTY: func() bool { return false }}, []string{"api", p, "-o", "json"})
		if code != 0 {
			t.Errorf("record %s: exit %d %s", p, code, errb.String())
			continue
		}
		clean, err := s.JSON(out.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		if leaks := scrub.Leaks(clean); len(leaks) > 0 {
			t.Errorf("record %s: not written, scrubber left %v", name, leaks)
			continue
		}
		if err := os.WriteFile(filepath.Join(recordedDir, name), append(clean, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s (review before committing)", name)
	}
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// TestRecordedFixturesHaveNoLeaks runs in CI: any committed recorded fixture
// must pass the leak check.
func TestRecordedFixturesHaveNoLeaks(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(recordedDir, "*.json"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if leaks := scrub.Leaks(b); len(leaks) > 0 {
			t.Errorf("%s: %v", f, leaks)
		}
	}
}
