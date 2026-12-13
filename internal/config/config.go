// Package config keeps the user's choices in %APPDATA%\SplitRoute\config.json.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// AppRule sends one program through one adapter.
type AppRule struct {
	Name    string `json:"name"`    // shown in the UI even when the program is gone
	Exe     string `json:"exe"`     // full path
	Adapter string `json:"adapter"` // adapter GUID
}

// Config is everything the app remembers.
type Config struct {
	Apps     map[string]AppRule `json:"apps"`     // by lower-case exe path
	Networks map[string]string  `json:"networks"` // network key -> user's name for it
}

// Store loads and saves the config file.
type Store struct {
	mu   sync.Mutex
	path string
	cfg  Config
}

func Open() (*Store, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "SplitRoute", "config.json")}
	s.cfg = Config{Apps: map[string]AppRule{}, Networks: map[string]string{}}
	b, err := os.ReadFile(s.path)
	if err == nil {
		if err := json.Unmarshal(b, &s.cfg); err != nil {
			return s, errors.New("settings file was damaged and has been reset")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return s, err
	}
	if s.cfg.Apps == nil {
		s.cfg.Apps = map[string]AppRule{}
	}
	if s.cfg.Networks == nil {
		s.cfg.Networks = map[string]string{}
	}
	return s, nil
}

// Snapshot returns a copy of the current config.
func (s *Store) Snapshot() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := Config{Apps: map[string]AppRule{}, Networks: map[string]string{}}
	for k, v := range s.cfg.Apps {
		c.Apps[k] = v
	}
	for k, v := range s.cfg.Networks {
		c.Networks[k] = v
	}
	return c
}

// SetAppRule saves a rule; an empty adapter removes it (Default).
func (s *Store) SetAppRule(key string, r AppRule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Adapter == "" {
		delete(s.cfg.Apps, key)
	} else {
		s.cfg.Apps[key] = r
	}
	return s.save()
}

// SetNetworkName names a network; an empty name removes it.
func (s *Store) SetNetworkName(key, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	name = strings.TrimSpace(name)
	if name == "" {
		delete(s.cfg.Networks, key)
	} else {
		s.cfg.Networks[key] = name
	}
	return s.save()
}

func (s *Store) save() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
