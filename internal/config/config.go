// Package config loads s247cli settings: flags > env > config file > defaults.
//
// File: <user config dir>/s247cli/config.toml, e.g.
//
//	default_profile = "default"
//
//	[profiles.default]
//	dc = "in"
//	client_id = "1000.XXXX"
//	port = 8765
//
// Secrets (client_secret) should come from S247_CLIENT_SECRET, not the file.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/BurntSushi/toml"
)

// DefaultClientID is the built-in OAuth client, stamped at build time with
// -ldflags "-X github.com/Austinjayaraj/s247Cli/internal/config.DefaultClientID=...".
// Empty until the official client is registered.
var DefaultClientID = ""

// Profile is one named account/data-center setup.
type Profile struct {
	DC           string `toml:"dc"`
	ClientID     string `toml:"client_id"`
	ClientSecret string `toml:"client_secret"`
	Port         int    `toml:"port"`
}

// File is the on-disk config.
type File struct {
	DefaultProfile string             `toml:"default_profile"`
	Profiles       map[string]Profile `toml:"profiles"`
}

// Settings are the resolved values a command uses.
type Settings struct {
	Profile      string
	DC           string
	ClientID     string
	ClientSecret string
	Port         int
	AccessToken  string // S247_ACCESS_TOKEN
	ConfigDir    string
	ConfigPath   string
}

// Env reads an environment variable.
type Env func(string) string

// Dir returns the s247cli config directory. S247_CONFIG_DIR overrides it.
func Dir(env Env) (string, error) {
	if d := env("S247_CONFIG_DIR"); d != "" {
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "s247cli"), nil
}

// Load reads the config file (missing is fine) and applies env overrides.
// profileFlag and dcFlag are the --profile and --dc values ("" if unset).
func Load(env Env, profileFlag, dcFlag string) (Settings, error) {
	dir, err := Dir(env)
	if err != nil {
		return Settings{}, err
	}
	s := Settings{ConfigDir: dir, ConfigPath: filepath.Join(dir, "config.toml")}

	var f File
	if _, err := toml.DecodeFile(s.ConfigPath, &f); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Settings{}, fmt.Errorf("reading %s: %w", s.ConfigPath, err)
	}

	s.Profile = first(profileFlag, env("S247_PROFILE"), f.DefaultProfile, "default")
	p := f.Profiles[s.Profile]

	s.DC = first(dcFlag, env("S247_DC"), p.DC)
	s.ClientID = first(env("S247_CLIENT_ID"), p.ClientID, DefaultClientID)
	s.ClientSecret = first(env("S247_CLIENT_SECRET"), p.ClientSecret)
	s.AccessToken = env("S247_ACCESS_TOKEN")
	s.Port = p.Port
	if v := env("S247_CALLBACK_PORT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 || n > 65535 {
			return Settings{}, fmt.Errorf("S247_CALLBACK_PORT=%q is not a valid port", v)
		}
		s.Port = n
	}
	return s, nil
}

func first(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
