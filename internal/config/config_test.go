package config

import (
	"os"
	"path/filepath"
	"testing"
)

func envMap(m map[string]string) Env { return func(k string) string { return m[k] } }

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	cfg := `default_profile = "work"
[profiles.work]
dc = "in"
client_id = "file-client"
port = 9000
`
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name               string
		env                map[string]string
		profileFlag, dcFlg string
		want               Settings
	}{
		{
			name: "file values",
			env:  map[string]string{"S247_CONFIG_DIR": dir},
			want: Settings{Profile: "work", DC: "in", ClientID: "file-client", Port: 9000},
		},
		{
			name: "env overrides file",
			env: map[string]string{"S247_CONFIG_DIR": dir, "S247_DC": "eu", "S247_CLIENT_ID": "env-client",
				"S247_CLIENT_SECRET": "s3", "S247_CALLBACK_PORT": "8800", "S247_ACCESS_TOKEN": "tok"},
			want: Settings{Profile: "work", DC: "eu", ClientID: "env-client", ClientSecret: "s3", Port: 8800, AccessToken: "tok"},
		},
		{
			name:  "flags override env",
			env:   map[string]string{"S247_CONFIG_DIR": dir, "S247_DC": "eu"},
			dcFlg: "jp", profileFlag: "other",
			want: Settings{Profile: "other", DC: "jp"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Load(envMap(tt.env), tt.profileFlag, tt.dcFlg)
			if err != nil {
				t.Fatal(err)
			}
			got.ConfigDir, got.ConfigPath = "", ""
			if got != tt.want {
				t.Errorf("got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestLoadMissingFileAndBadPort(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(envMap(map[string]string{"S247_CONFIG_DIR": dir}), "", "")
	if err != nil || s.Profile != "default" {
		t.Fatalf("missing file: %+v %v", s, err)
	}
	if _, err := Load(envMap(map[string]string{"S247_CONFIG_DIR": dir, "S247_CALLBACK_PORT": "abc"}), "", ""); err == nil {
		t.Error("expected bad port error")
	}
}
