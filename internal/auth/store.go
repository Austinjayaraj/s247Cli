package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/zalando/go-keyring"
)

// ErrNotLoggedIn means no token is stored for the profile.
var ErrNotLoggedIn = errors.New("not logged in")

// Store persists tokens per profile.
type Store interface {
	Load(profile string) (*Token, error) // ErrNotLoggedIn if absent
	Save(profile string, t *Token) error
	Delete(profile string) error
	Name() string // "keyring" or "file", shown in `auth status`
}

const keyringService = "s247cli"

// KeyringStore keeps tokens in the OS credential store (Windows Credential
// Manager, macOS Keychain, Linux Secret Service).
type KeyringStore struct{}

// Name implements Store.
func (KeyringStore) Name() string { return "keyring" }

// Load implements Store.
func (KeyringStore) Load(profile string) (*Token, error) {
	s, err := keyring.Get(keyringService, profile)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, ErrNotLoggedIn
	}
	if err != nil {
		return nil, err
	}
	var t Token
	if err := json.Unmarshal([]byte(s), &t); err != nil {
		return nil, fmt.Errorf("stored token is corrupt: %w", err)
	}
	return &t, nil
}

// Save implements Store.
func (KeyringStore) Save(profile string, t *Token) error {
	b, err := json.Marshal(t) //nolint:gosec // persisting the token in the OS keyring is this store's purpose
	if err != nil {
		return err
	}
	return keyring.Set(keyringService, profile, string(b))
}

// Delete implements Store.
func (KeyringStore) Delete(profile string) error {
	err := keyring.Delete(keyringService, profile)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

// FileStore keeps tokens in a JSON file readable only by the user (0600).
type FileStore struct {
	Path string
	mu   sync.Mutex
}

// Name implements Store.
func (*FileStore) Name() string { return "file" }

func (f *FileStore) read() (map[string]*Token, error) {
	m := map[string]*Token{}
	b, err := os.ReadFile(f.Path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return m, nil
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("credentials file %s is corrupt: %w", f.Path, err)
	}
	return m, nil
}

func (f *FileStore) write(m map[string]*Token) error {
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(m, "", "  ") //nolint:gosec // persisting tokens to a 0600 file is this store's purpose
	if err != nil {
		return err
	}
	tmp := f.Path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f.Path)
}

// Load implements Store.
func (f *FileStore) Load(profile string) (*Token, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.read()
	if err != nil {
		return nil, err
	}
	t, ok := m[profile]
	if !ok || t == nil {
		return nil, ErrNotLoggedIn
	}
	return t, nil
}

// Save implements Store.
func (f *FileStore) Save(profile string, t *Token) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.read()
	if err != nil {
		return err
	}
	m[profile] = t
	return f.write(m)
}

// Delete implements Store.
func (f *FileStore) Delete(profile string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.read()
	if err != nil {
		return err
	}
	if _, ok := m[profile]; !ok {
		return nil
	}
	delete(m, profile)
	if len(m) == 0 {
		err := os.Remove(f.Path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return f.write(m)
}

// AutoStore uses the keyring and falls back to the file when the keyring is
// unavailable (e.g. headless Linux without Secret Service).
type AutoStore struct {
	Keyring Store
	File    Store
	used    string
}

// Name reports which backend served the last call.
func (a *AutoStore) Name() string {
	if a.used == "" {
		return a.Keyring.Name()
	}
	return a.used
}

// Load implements Store: keyring first, then file.
func (a *AutoStore) Load(profile string) (*Token, error) {
	t, err := a.Keyring.Load(profile)
	if err == nil {
		a.used = a.Keyring.Name()
		return t, nil
	}
	t, ferr := a.File.Load(profile)
	if ferr == nil {
		a.used = a.File.Name()
		return t, nil
	}
	if errors.Is(err, ErrNotLoggedIn) || errors.Is(ferr, ErrNotLoggedIn) {
		return nil, ErrNotLoggedIn
	}
	return nil, ferr
}

// Save implements Store: keyring if it works, otherwise file.
func (a *AutoStore) Save(profile string, t *Token) error {
	if err := a.Keyring.Save(profile, t); err == nil {
		a.used = a.Keyring.Name()
		_ = a.File.Delete(profile) // don't leave a stale copy behind
		return nil
	}
	a.used = a.File.Name()
	return a.File.Save(profile, t)
}

// Delete implements Store: removes from both.
func (a *AutoStore) Delete(profile string) error {
	kerr := a.Keyring.Delete(profile)
	ferr := a.File.Delete(profile)
	if ferr != nil {
		return ferr
	}
	if kerr != nil && !errors.Is(kerr, keyring.ErrUnsupportedPlatform) {
		// The keyring may simply be unavailable; that's fine if the file is gone.
		return nil
	}
	return nil
}

// DefaultStore returns the store for this machine. S247_TOKEN_STORE=file
// forces the file backend.
func DefaultStore(configDir string, env Env) Store {
	file := &FileStore{Path: filepath.Join(configDir, "credentials.json")}
	if env("S247_TOKEN_STORE") == "file" {
		return file
	}
	return &AutoStore{Keyring: KeyringStore{}, File: file}
}
