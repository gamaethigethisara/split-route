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
	Name     string `json:"name"`     // shown in the UI even when the program is gone
	Exe      string `json:"exe"`      // full path
	Adapter  string `json:"adapter"`  // adapter GUID, "" = normal internet
	DownKbps int    `json:"downKbps"` // download limit, 0 = none
	UpKbps   int    `json:"upKbps"`   // upload limit, 0 = none
}

// SiteRule sends a website (one or more domains) through one adapter.
type SiteRule struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Domains  []string `json:"domains"`
	Adapter  string   `json:"adapter"` // "" = normal internet
	DownKbps int      `json:"downKbps"`
	UpKbps   int      `json:"upKbps"`
}

// Settings are the Settings screen's choices.
type Settings struct {
	RoutingOff     bool   `json:"routingOff"`     // master switch (default on)
	Preferred      string `json:"preferred"`      // adapter for normal internet, "" = Windows decides
	BlockIfGone    bool   `json:"blockIfGone"`    // chosen adapter missing: block instead of normal connection
	StartMinimized bool   `json:"startMinimized"` // when started with Windows
	NoUpdateCheck  bool   `json:"noUpdateCheck"`  // don't look for new builds on GitHub
}

// Config is everything the app remembers.
type Config struct {
	Apps     map[string]AppRule `json:"apps"`     // by app key
	Sites    []SiteRule         `json:"sites"`    // website rules, in order
	Networks map[string]string  `json:"networks"` // network key -> user's name for it
	Settings Settings           `json:"settings"`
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
	for _, r := range s.cfg.Sites {
		r.Domains = append([]string(nil), r.Domains...)
		c.Sites = append(c.Sites, r)
	}
	c.Settings = s.cfg.Settings
	return c
}

// SetAppRule saves a rule; one with no adapter and no limit is removed.
func (s *Store) SetAppRule(key string, r AppRule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Adapter == "" && r.DownKbps <= 0 && r.UpKbps <= 0 {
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

// SetSite adds a website rule or replaces the one with the same ID.
func (s *Store) SetSite(r SiteRule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.cfg.Sites {
		if s.cfg.Sites[i].ID == r.ID {
			s.cfg.Sites[i] = r
			return s.save()
		}
	}
	s.cfg.Sites = append(s.cfg.Sites, r)
	return s.save()
}

// DeleteSite removes a website rule.
func (s *Store) DeleteSite(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.cfg.Sites[:0]
	for _, r := range s.cfg.Sites {
		if r.ID != id {
			out = append(out, r)
		}
	}
	s.cfg.Sites = out
	return s.save()
}

// SetSettings saves the Settings screen.
func (s *Store) SetSettings(v Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.Settings = v
	return s.save()
}
