package scrub

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestScrubRemovesIdentifyingData(t *testing.T) {
	in := `{"code":0,"data":{"monitors":[
	 {"monitor_id":"355000001863001","name":"Acme Checkout","monitor_type":"URL","status":0,
	  "website":"https://shop.acme-corp.io/cart?x=1","down_reason":"Host shop.acme-corp.io (203.0.113.7) unreachable from 10.0.0.5",
	  "tags":["prod-team"],"attribute_label":"Response Time","unit":"ms","owner":"jane.doe@acme-corp.io",
	  "auth_password":"hunter2","refresh":"1000.0123456789abcdef0123.0123456789abcdef0123","num_id":355000001863001},
	 {"monitor_id":"355000001863001","name":"Acme Checkout","ipv6":"2001:0db8:85a3:0000:0000:8a2e:0370:7334"}]}}`
	s := New()
	out, err := s.JSON([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, leak := range []string{"355000001863001", "Acme", "acme-corp", "203.0.113.7", "10.0.0.5", "jane", "hunter2", "0123456789abcdef", "prod-team", "8a2e"} {
		if strings.Contains(got, leak) {
			t.Errorf("leaked %q:\n%s", leak, got)
		}
	}
	// Site24x7 labels and enums survive; same input -> same replacement.
	var v struct {
		Data struct {
			Monitors []map[string]any `json:"monitors"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatal(err)
	}
	m0, m1 := v.Data.Monitors[0], v.Data.Monitors[1]
	if m0["attribute_label"] != "Response Time" || m0["monitor_type"] != "URL" || m0["unit"] != "ms" {
		t.Errorf("labels changed: %v", m0)
	}
	if m0["monitor_id"] != m1["monitor_id"] || m0["name"] != m1["name"] || m0["name"] != "monitor-1" {
		t.Errorf("not consistent: %v vs %v", m0, m1)
	}
	if m0["num_id"] != m0["monitor_id"].(string) && m0["num_id"].(float64) != 100000000000000001 {
		t.Errorf("numeric id %v", m0["num_id"])
	}
	if l := Leaks(out); len(l) != 0 {
		t.Errorf("Leaks found %v in\n%s", l, got)
	}
}

// Shapes seen on a real account (2026-12-08).
func TestScrubLiveShapes(t *testing.T) {
	in := `{"data":[{"asn":"16509","webpage_list":[{"page_name":"/projects/secret-app","page_url":"https://me.dev/projects/secret-app"}],
	  "custom_headers":[{"name":"X-Api-Key","value":"abc123"}]}]}`
	out, err := New().JSON([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, leak := range []string{"16509", "secret-app", "me.dev", "X-Api-Key", "abc123"} {
		if strings.Contains(got, leak) {
			t.Errorf("leaked %q:\n%s", leak, got)
		}
	}
	if !strings.Contains(got, `"/page-1"`) || !strings.Contains(got, `"64496"`) {
		t.Errorf("replacements missing:\n%s", got)
	}
}

func TestLeaksDetects(t *testing.T) {
	l := Leaks([]byte(`{"a":"real.company.com","b":"1.2.3.4","c":"x@y.org","d":"355000001863001"}`))
	joined := strings.Join(l, "|")
	for _, want := range []string{"host: real.company.com", "ipv4: 1.2.3.4", "email: x@y.org", "id: 355000001863001"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %v", want, l)
		}
	}
}
