package output

import (
	"bytes"
	"strings"
	"testing"
)

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDetectAgent(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"none", nil, ""},
		{"claude", map[string]string{"CLAUDECODE": "1"}, "claude-code"},
		{"claude false", map[string]string{"CLAUDECODE": "0"}, ""},
		{"codex presence", map[string]string{"CODEX_SESSION_ID": "abc"}, "codex"},
		{"cursor", map[string]string{"CURSOR_AGENT": "true"}, "cursor"},
		{"forced human", map[string]string{"CLAUDECODE": "1", "S247_AGENT": "0"}, ""},
		{"generic", map[string]string{"AI_AGENT": "1"}, "generic"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DetectAgent(envOf(tt.env)); got != tt.want {
				t.Errorf("got %q want %q", got, tt.want)
			}
		})
	}
}

func TestResolve(t *testing.T) {
	tests := []struct {
		name  string
		flag  string
		env   map[string]string
		tty   bool
		agent string
		want  string
		err   bool
	}{
		{"tty human", "", nil, true, "", Table, false},
		{"pipe", "", nil, false, "", JSON, false},
		{"agent on tty", "", nil, true, "claude-code", JSON, false},
		{"flag wins", "table", nil, false, "claude-code", Table, false},
		{"env", "", map[string]string{"S247_OUTPUT": "yaml"}, true, "", YAML, false},
		{"bad", "xml", nil, true, "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(tt.flag, envOf(tt.env), tt.tty, tt.agent)
			if (err != nil) != tt.err || got != tt.want {
				t.Errorf("got %q err=%v", got, err)
			}
		})
	}
}

func TestRenderJSONIsOneCompactDocument(t *testing.T) {
	var out bytes.Buffer
	r := Renderer{Format: JSON, Out: &out}
	type row struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := r.Write([]row{{"1", "a"}, {"2", "b"}}, &Meta{Count: 2}); err != nil {
		t.Fatal(err)
	}
	want := `{"data":[{"id":"1","name":"a"},{"id":"2","name":"b"}],"meta":{"count":2,"truncated":false}}` + "\n"
	if out.String() != want {
		t.Errorf("got %s", out.String())
	}
}

func TestRenderTable(t *testing.T) {
	var out bytes.Buffer
	r := Renderer{Format: Table, Out: &out}
	data := []map[string]any{{"name": "web", "status": "up", "tags": []string{"a", "b"}}, {"name": "db", "status": "down", "tags": nil}}
	if err := r.Write(data, nil, "name", "status", "tags"); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"NAME", "STATUS", "web", "a,b", "db", "down", "-"} {
		if !strings.Contains(got, want) {
			t.Errorf("table missing %q:\n%s", want, got)
		}
	}
	out.Reset()
	_ = r.Write(map[string]any{"logged_in": true, "dc": "in"}, nil, "logged_in", "dc")
	if !strings.HasPrefix(out.String(), "logged_in  true\ndc") {
		t.Errorf("kv table: %q", out.String())
	}
	out.Reset()
	_ = r.Write([]any{}, nil)
	if !strings.Contains(out.String(), "(no results)") {
		t.Errorf("empty: %q", out.String())
	}
}

func TestRenderYAML(t *testing.T) {
	var out bytes.Buffer
	r := Renderer{Format: YAML, Out: &out}
	_ = r.Write(map[string]any{"a": 1}, nil)
	if out.String() != "data:\n  a: 1\n" {
		t.Errorf("got %q", out.String())
	}
}

func TestWriteError(t *testing.T) {
	var errb bytes.Buffer
	e := Errorf(ExitAuth, "not_logged_in", "run: s247cli auth login", "not logged in")
	(&Renderer{Format: JSON, Err: &errb}).WriteError(e)
	if errb.String() != `{"error":{"code":"not_logged_in","message":"not logged in","hint":"run: s247cli auth login"}}`+"\n" {
		t.Errorf("json err: %s", errb.String())
	}
	errb.Reset()
	(&Renderer{Format: Table, Err: &errb}).WriteError(e)
	if errb.String() != "Error: not logged in\nHint: run: s247cli auth login\n" {
		t.Errorf("text err: %q", errb.String())
	}
	if AsError(e).Exit != ExitAuth || AsError(errTest{}).Exit != ExitAPI {
		t.Error("AsError exit mapping")
	}
}

type errTest struct{}

func (errTest) Error() string { return "boom" }

func TestPrettyJSON(t *testing.T) {
	for _, tc := range []struct {
		flag, tty bool
		agent     string
		want      bool
	}{
		{false, true, "", true},
		{false, false, "", false},
		{false, true, "claude-code", false},
		{true, false, "", true},
		{true, true, "generic", true},
	} {
		if got := PrettyJSON(tc.flag, tc.tty, tc.agent); got != tc.want {
			t.Errorf("PrettyJSON(%v,%v,%q)=%v want %v", tc.flag, tc.tty, tc.agent, got, tc.want)
		}
	}
	var b strings.Builder
	r := &Renderer{Format: JSON, Out: &b, Pretty: true}
	if err := r.Write(map[string]int{"a": 1}, &Meta{Count: 1}); err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"data\": {\n    \"a\": 1\n  },\n  \"meta\": {\n    \"count\": 1,\n    \"truncated\": false\n  }\n}\n"
	if b.String() != want {
		t.Errorf("pretty output:\n%s\nwant:\n%s", b.String(), want)
	}
}
