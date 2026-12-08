// Package dc maps Site24x7/Zoho data centers to their Accounts (OAuth) and
// Site24x7 API root URLs.
//
// Source: https://www.site24x7.com/help/api/ ("API Root Endpoint" and
// "Zoho Accounts Root Endpoint" tables). Verified 2026-12-08; see
// testdata/docs/site24x7_constants.txt.
package dc

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// DC is one Site24x7 data center.
type DC struct {
	Code        string // short code used by --dc, e.g. "us"
	Name        string // human name from the docs
	AccountsURL string // Zoho Accounts root (OAuth server)
	APIURL      string // Site24x7 REST API root (includes /api)
	ConsoleURL  string // Zoho API Console for registering OAuth clients
}

var all = []DC{
	{"us", "United States", "https://accounts.zoho.com", "https://www.site24x7.com/api", "https://api-console.zoho.com"},
	{"eu", "Europe", "https://accounts.zoho.eu", "https://www.site24x7.eu/api", "https://api-console.zoho.eu"},
	{"cn", "China", "https://accounts.zoho.com.cn", "https://www.site24x7.cn/api", "https://api-console.zoho.com.cn"},
	{"in", "India", "https://accounts.zoho.in", "https://www.site24x7.in/api", "https://api-console.zoho.in"},
	{"au", "Australia", "https://accounts.zoho.com.au", "https://www.site24x7.net.au/api", "https://api-console.zoho.com.au"},
	{"jp", "Japan", "https://accounts.zoho.jp", "https://app.site24x7.jp/api", "https://api-console.zoho.jp"},
	{"ca", "Canada", "https://accounts.zohocloud.ca", "https://www.site24x7.ca/api", "https://api-console.zohocloud.ca"},
	{"uk", "United Kingdom", "https://accounts.zoho.uk", "https://app.site24x7.uk/api", "https://api-console.zoho.uk"},
	{"ae", "United Arab Emirates", "https://accounts.zoho.ae", "https://app.site24x7.ae/api", "https://api-console.zoho.ae"},
	{"sa", "Saudi Arabia", "https://accounts.zoho.sa", "https://www.site24x7.sa/api", "https://api-console.zoho.sa"},
}

// Default is the data center used when none is configured.
const Default = "us"

// All returns every known data center.
func All() []DC { return append([]DC(nil), all...) }

// Codes returns the sorted list of DC codes, for help text and validation.
func Codes() []string {
	out := make([]string, 0, len(all))
	for _, d := range all {
		out = append(out, d.Code)
	}
	sort.Strings(out)
	return out
}

// ByCode looks up a data center by its short code (case-insensitive).
func ByCode(code string) (DC, error) {
	c := strings.ToLower(strings.TrimSpace(code))
	if c == "com" { // common alias
		c = "us"
	}
	for _, d := range all {
		if d.Code == c {
			return d, nil
		}
	}
	return DC{}, fmt.Errorf("unknown data center %q (valid: %s)", code, strings.Join(Codes(), ", "))
}

// ByAccountsServer finds the DC whose Accounts host matches the given URL,
// e.g. the `accounts-server` parameter Zoho appends to the OAuth redirect.
func ByAccountsServer(raw string) (DC, bool) {
	host := hostOf(raw)
	for _, d := range all {
		if hostOf(d.AccountsURL) == host {
			return d, true
		}
	}
	return DC{}, false
}

// ByAPIDomain finds the DC whose Site24x7 API host matches the given URL.
func ByAPIDomain(raw string) (DC, bool) {
	host := hostOf(raw)
	for _, d := range all {
		if hostOf(d.APIURL) == host {
			return d, true
		}
	}
	return DC{}, false
}

// ByLocation maps Zoho's `location` redirect parameter (e.g. "in", "eu") to
// a DC. Zoho's docs show "in" as an example; other values are assumed to
// match our codes and must be confirmed in the OAuth spike.
func ByLocation(loc string) (DC, bool) {
	d, err := ByCode(loc)
	return d, err == nil
}

func hostOf(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}
