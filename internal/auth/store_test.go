package auth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestFileStoreRoundTripAndPermissions(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "credentials.json")
	s := &FileStore{Path: p}
	if _, err := s.Load("default"); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("empty load: %v", err)
	}
	tok := &Token{AccessToken: "a", RefreshToken: "r", DC: "in", ExpiresAt: time.Unix(1e9, 0).UTC()}
	if err := s.Save("default", tok); err != nil {
		t.Fatal(err)
	}
	if err := s.Save("work", &Token{AccessToken: "b"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load("default")
	if err != nil || got.RefreshToken != "r" || got.DC != "in" || !got.ExpiresAt.Equal(tok.ExpiresAt) {
		t.Fatalf("load: %+v %v", got, err)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(p)
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("perm %v", fi.Mode().Perm())
		}
	}
	if err := s.Delete("default"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("default"); !errors.Is(err, ErrNotLoggedIn) {
		t.Error("deleted profile still loads")
	}
	if _, err := s.Load("work"); err != nil {
		t.Error("other profile lost")
	}
	_ = s.Delete("work")
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("file should be removed when empty")
	}
}

// brokenStore simulates an unavailable keyring.
type brokenStore struct{}

func (brokenStore) Name() string                { return "keyring" }
func (brokenStore) Load(string) (*Token, error) { return nil, errors.New("no keyring") }
func (brokenStore) Save(string, *Token) error   { return errors.New("no keyring") }
func (brokenStore) Delete(string) error         { return errors.New("no keyring") }

func TestAutoStoreFallsBackToFile(t *testing.T) {
	f := &FileStore{Path: filepath.Join(t.TempDir(), "c.json")}
	a := &AutoStore{Keyring: brokenStore{}, File: f}
	if err := a.Save("p", &Token{AccessToken: "x"}); err != nil {
		t.Fatal(err)
	}
	if a.Name() != "file" {
		t.Errorf("name %s", a.Name())
	}
	got, err := a.Load("p")
	if err != nil || got.AccessToken != "x" {
		t.Fatalf("%+v %v", got, err)
	}
	if err := a.Delete("p"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Load("p"); !errors.Is(err, ErrNotLoggedIn) {
		t.Errorf("after delete: %v", err)
	}
}

func TestManagerRefreshesNearExpiry(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	f := &FileStore{Path: filepath.Join(t.TempDir(), "c.json")}
	fresh := &Token{AccessToken: "ok", ExpiresAt: now.Add(10 * time.Minute)}
	_ = f.Save("default", fresh)
	m := &Manager{Store: f, Profile: "default", Now: func() time.Time { return now }}
	got, err := m.Token(context.Background(), false)
	if err != nil || got.AccessToken != "ok" {
		t.Fatalf("fresh token: %+v %v", got, err)
	}
	// Env token wins and is never refreshed.
	m.EnvToken = "envtok"
	if got, _ := m.Token(context.Background(), false); got.AccessToken != "envtok" {
		t.Error("env token not used")
	}
	if _, err := m.Token(context.Background(), true); err == nil {
		t.Error("forced refresh of env token must fail")
	}
}

func TestTokenExpiringWithin(t *testing.T) {
	now := time.Now()
	var nilTok *Token
	cases := []struct {
		name string
		tok  *Token
		want bool
	}{
		{"nil", nilTok, true},
		{"empty", &Token{}, true},
		{"fresh", &Token{AccessToken: "a", ExpiresAt: now.Add(time.Hour)}, false},
		{"soon", &Token{AccessToken: "a", ExpiresAt: now.Add(30 * time.Second)}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.tok.ExpiringWithin(time.Minute, now); got != c.want {
				t.Errorf("got %v", got)
			}
		})
	}
}

func TestBrowserAvailable(t *testing.T) {
	env := func(m map[string]string) Env { return func(k string) string { return m[k] } }
	cases := []struct {
		name string
		goos string
		env  map[string]string
		want bool
	}{
		{"windows", "windows", nil, true},
		{"mac", "darwin", nil, true},
		{"linux no display", "linux", nil, false},
		{"linux x11", "linux", map[string]string{"DISPLAY": ":0"}, true},
		{"linux wayland", "linux", map[string]string{"WAYLAND_DISPLAY": "w"}, true},
		{"ssh", "windows", map[string]string{"SSH_CONNECTION": "1 2 3 4"}, false},
		{"forced off", "darwin", map[string]string{"S247_NO_BROWSER": "1"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got, _ := BrowserAvailable(c.goos, env(c.env)); got != c.want {
				t.Errorf("got %v", got)
			}
		})
	}
}

func TestDeviceIntervalUnits(t *testing.T) {
	cases := []struct {
		raw  int64
		want time.Duration
	}{{5000, 5 * time.Second}, {10, 10 * time.Second}, {0, 5 * time.Second}, {1000, 5 * time.Second}}
	for _, c := range cases {
		d := &DeviceCode{IntervalRaw: c.raw}
		if got := d.Interval(); got != c.want {
			t.Errorf("raw %d: got %v want %v", c.raw, got, c.want)
		}
	}
}
