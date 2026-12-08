package dc

import "testing"

// Expected values copied from the official docs tables at
// https://www.site24x7.com/help/api/ (checked 2026-12-08). One subtest per DC.
func TestDataCentersMatchOfficialDocs(t *testing.T) {
	want := map[string][2]string{ // code -> {accounts, api}
		"us": {"https://accounts.zoho.com", "https://www.site24x7.com/api"},
		"eu": {"https://accounts.zoho.eu", "https://www.site24x7.eu/api"},
		"cn": {"https://accounts.zoho.com.cn", "https://www.site24x7.cn/api"},
		"in": {"https://accounts.zoho.in", "https://www.site24x7.in/api"},
		"au": {"https://accounts.zoho.com.au", "https://www.site24x7.net.au/api"},
		"jp": {"https://accounts.zoho.jp", "https://app.site24x7.jp/api"},
		"ca": {"https://accounts.zohocloud.ca", "https://www.site24x7.ca/api"},
		"uk": {"https://accounts.zoho.uk", "https://app.site24x7.uk/api"},
		"ae": {"https://accounts.zoho.ae", "https://app.site24x7.ae/api"},
		"sa": {"https://accounts.zoho.sa", "https://www.site24x7.sa/api"},
	}
	if len(All()) != len(want) {
		t.Fatalf("have %d DCs, docs list %d", len(All()), len(want))
	}
	for code, w := range want {
		t.Run(code, func(t *testing.T) {
			d, err := ByCode(code)
			if err != nil {
				t.Fatal(err)
			}
			if d.AccountsURL != w[0] {
				t.Errorf("accounts: got %s want %s", d.AccountsURL, w[0])
			}
			if d.APIURL != w[1] {
				t.Errorf("api: got %s want %s", d.APIURL, w[1])
			}
		})
	}
}

func TestByCodeAliasesAndErrors(t *testing.T) {
	if d, _ := ByCode(" COM "); d.Code != "us" {
		t.Errorf("com alias: got %q", d.Code)
	}
	if _, err := ByCode("mars"); err == nil {
		t.Error("expected error for unknown DC")
	}
}

func TestByAccountsServer(t *testing.T) {
	cases := map[string]string{
		"https://accounts.zoho.in":       "in",
		"https://accounts.zoho.in/":      "in",
		"accounts.zoho.eu":               "eu",
		"https://ACCOUNTS.ZOHOCLOUD.CA":  "ca",
		"https://accounts.zoho.com.au/x": "au",
	}
	for in, want := range cases {
		d, ok := ByAccountsServer(in)
		if !ok || d.Code != want {
			t.Errorf("%s: got %q ok=%v want %q", in, d.Code, ok, want)
		}
	}
	if _, ok := ByAccountsServer("https://evil.example.com"); ok {
		t.Error("unknown host must not match")
	}
}

func TestByAPIDomain(t *testing.T) {
	d, ok := ByAPIDomain("https://app.site24x7.jp")
	if !ok || d.Code != "jp" {
		t.Errorf("got %q ok=%v", d.Code, ok)
	}
}
