// Package scrub removes account-identifying data from recorded Site24x7
// responses before they become test fixtures.
//
// It replaces, consistently across one Scrubber's lifetime (so references
// between files still line up):
//   - IDs: any string or number of 9+ digits -> 100000000000000001, ...
//   - names: values of name-like keys (name, display_name, group_name, ...)
//     -> "monitor-1", "group-1", ...
//   - URLs, emails, IPv4/IPv6 addresses and hostnames anywhere in strings
//   - Zoho OAuth tokens (1000.<hex>.<hex>)
//   - values of secret-like keys (password, token, secret, key, auth...)
//
// Scrubbing is best-effort. A human must still read every fixture before it
// is committed.
package scrub

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Scrubber holds the replacement maps.
type Scrubber struct {
	ids   map[string]string
	names map[string]string
	hosts map[string]string
	n     map[string]int
}

// New returns an empty Scrubber.
func New() *Scrubber {
	return &Scrubber{ids: map[string]string{}, names: map[string]string{}, hosts: map[string]string{}, n: map[string]int{}}
}

var (
	reToken = regexp.MustCompile(`1000\.[0-9a-fA-F]{20,}\.[0-9a-fA-F]{20,}`)
	reEmail = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	reURL   = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.\-]*://[^\s"'<>]+`)
	reIPv4  = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	reIPv6  = regexp.MustCompile(`\b(?:[0-9a-fA-F]{1,4}:){2,7}[0-9a-fA-F]{1,4}\b`)
	// Hostnames: labels with at least one dot and a letter TLD.
	reHost = regexp.MustCompile(`(?i)\b(?:[a-z0-9](?:[a-z0-9\-]{0,61}[a-z0-9])?\.)+[a-z]{2,24}\b`)
	reID   = regexp.MustCompile(`^\d{9,}$`)
	reIDIn = regexp.MustCompile(`\b\d{9,}\b`)
)

// nameKeys hold human-chosen names; their values are replaced wholesale.
var nameKeys = map[string]string{
	"name": "monitor", "display_name": "monitor", "monitor_name": "monitor",
	"resource_name": "monitor", "sourcename": "monitor", "monitorgroup": "group", "globalservicename": "host",
	"group_name": "group", "dashboard_name": "dashboard", "widget_name": "widget",
	"user_name": "user", "username": "user", "email_address": "email", "email": "email",
	"description": "text", "host_name": "host", "hostname": "host", "server": "host",
	"dns_host": "host", "domain_name": "host", "website": "url", "url": "url",
	"tags": "tag", "tag_name": "tag", "location_name": "", "serverinfo": "host",
	"down_reason": "", "reason": "",
	// Seen live: webpage_list[].page_name holds site paths like /projects/x.
	"page_name": "path", "page_path": "path", "path": "path", "uri": "path",
}

// secretKeys are dropped to a fixed placeholder whatever their value.
var secretKeys = []string{"password", "passwd", "secret", "token", "apikey", "api_key", "auth", "credential", "cookie", "private"}

// redactAllKeys: everything under these keys becomes REDACTED (header
// values can carry credentials).
var redactAllKeys = []string{"header", "cookie"}

// asnKeys hold autonomous system numbers, which point at the hosting
// provider; they are replaced with 64496 (RFC 5398 documentation ASN).
var asnKeys = map[string]bool{"asn": true}

// keepKeys are never treated as names (they are enums or labels from Site24x7
// itself, not user data).
var keepKeys = map[string]bool{
	"status_name": true, "attribute_label": true, "attribute_key": true, "attributeName": true,
	"monitor_type": true, "type": true, "unit": true, "server_type": true, "message": true,
}

// JSON scrubs a JSON document.
func (s *Scrubber) JSON(in []byte) ([]byte, error) {
	var v any
	dec := json.NewDecoder(strings.NewReader(string(in)))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("scrub: %w", err)
	}
	v = s.walk("", v)
	return json.MarshalIndent(v, "", "  ")
}

func (s *Scrubber) walk(key string, v any) any {
	switch x := v.(type) {
	case map[string]any:
		for _, rk := range redactAllKeys {
			if strings.Contains(strings.ToLower(key), rk) {
				return redactAll(x)
			}
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys) // deterministic numbering
		out := make(map[string]any, len(x))
		for _, k := range keys {
			out[k] = s.walk(k, x[k])
		}
		return out
	case []any:
		for _, rk := range redactAllKeys {
			if strings.Contains(strings.ToLower(key), rk) {
				return redactAll(x)
			}
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = s.walk(key, e)
		}
		return out
	case json.Number:
		if reID.MatchString(x.String()) {
			n, _ := strconv.ParseInt(s.id(x.String()), 10, 64)
			return json.Number(strconv.FormatInt(n, 10))
		}
		return x
	case string:
		return s.str(key, x)
	default:
		return v
	}
}

func (s *Scrubber) str(key, v string) string {
	lk := strings.ToLower(key)
	if asnKeys[lk] && v != "" {
		return "64496"
	}
	if !keepKeys[key] {
		for _, sk := range secretKeys {
			if strings.Contains(lk, sk) && v != "" {
				return "REDACTED"
			}
		}
	}
	if reID.MatchString(v) {
		return s.id(v)
	}
	if kind, ok := nameKeys[lk]; ok && !keepKeys[key] && v != "" && v != "-" {
		if kind == "" { // free text: scrub embedded data only
			return s.text(v)
		}
		return s.name(kind, v)
	}
	return s.text(v)
}

// text scrubs identifying fragments inside free text.
func (s *Scrubber) text(v string) string {
	v = reToken.ReplaceAllString(v, "1000.REDACTED.REDACTED")
	v = reEmail.ReplaceAllStringFunc(v, func(m string) string { return s.name("email", m) + "@example.com" })
	v = reURL.ReplaceAllStringFunc(v, func(m string) string { return "https://" + s.host(hostOf(m)) + "/" })
	v = reIPv4.ReplaceAllString(v, "192.0.2.1")
	v = reIPv6.ReplaceAllString(v, "2001:db8::1")
	v = reHost.ReplaceAllStringFunc(v, func(m string) string {
		if strings.HasSuffix(m, ".example") || strings.HasSuffix(m, "example.com") || strings.HasSuffix(m, ".invalid") {
			return m
		}
		return s.host(m)
	})
	v = reIDIn.ReplaceAllStringFunc(v, s.id)
	return v
}

// redactAll replaces every non-empty string under v with REDACTED, keeping
// the shape.
func redactAll(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = redactAll(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = redactAll(e)
		}
		return out
	case string:
		if x == "" {
			return x
		}
		return "REDACTED"
	default:
		return v
	}
}

func hostOf(u string) string {
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	if i := strings.IndexAny(u, "/?#:"); i >= 0 {
		u = u[:i]
	}
	return strings.ToLower(u)
}

func (s *Scrubber) id(v string) string {
	if r, ok := s.ids[v]; ok {
		return r
	}
	s.n["id"]++
	r := strconv.FormatInt(100000000000000000+int64(s.n["id"]), 10)
	s.ids[v] = r
	return r
}

func (s *Scrubber) name(kind, v string) string {
	k := kind + "\x00" + v
	if r, ok := s.names[k]; ok {
		return r
	}
	s.n[kind]++
	var r string
	switch kind {
	case "url":
		r = "https://" + kind + "-" + strconv.Itoa(s.n[kind]) + ".example.com/"
	case "host":
		r = "host-" + strconv.Itoa(s.n[kind]) + ".example.com"
	case "path":
		r = "/page-" + strconv.Itoa(s.n[kind])
	default:
		r = kind + "-" + strconv.Itoa(s.n[kind])
	}
	s.names[k] = r
	return r
}

func (s *Scrubber) host(h string) string {
	h = strings.ToLower(h)
	if r, ok := s.hosts[h]; ok {
		return r
	}
	s.n["host"]++
	r := "host-" + strconv.Itoa(s.n["host"]) + ".example.com"
	s.hosts[h] = r
	return r
}

// Leaks reports suspicious leftovers in scrubbed output: tokens, emails,
// IPs, non-example hostnames and long digit runs that are not scrubber IDs.
// Fixture tests fail if it returns anything.
func Leaks(b []byte) []string {
	s := string(b)
	var out []string
	add := func(kind string, ms []string) {
		for _, m := range ms {
			out = append(out, kind+": "+m)
		}
	}
	add("token", reToken.FindAllString(s, -1))
	for _, e := range reEmail.FindAllString(s, -1) {
		if !strings.HasSuffix(e, "@example.com") {
			out = append(out, "email: "+e)
		}
	}
	for _, ip := range reIPv4.FindAllString(s, -1) {
		if ip != "192.0.2.1" {
			out = append(out, "ipv4: "+ip)
		}
	}
	for _, h := range reHost.FindAllString(s, -1) {
		l := strings.ToLower(h)
		if !strings.HasSuffix(l, "example.com") && !strings.HasSuffix(l, ".example") && !strings.HasSuffix(l, ".invalid") {
			out = append(out, "host: "+h)
		}
	}
	for _, d := range reIDIn.FindAllString(s, -1) {
		if !strings.HasPrefix(d, "1000000000000") {
			out = append(out, "id: "+d)
		}
	}
	return out
}
