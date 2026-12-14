package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"strings"

	"github.com/gamaethigethisara/split-route/internal/apps"
	"github.com/gamaethigethisara/split-route/internal/config"
	"github.com/gamaethigethisara/split-route/internal/engine"
	"github.com/gamaethigethisara/split-route/internal/netinfo"
	"github.com/gamaethigethisara/split-route/internal/system"
)

// App is the object the UI talks to (bound to window.go.main.App).
type App struct {
	ctx      context.Context
	sampler  *netinfo.Sampler
	store    *config.Store
	storeErr error
	engine   *engine.Engine
}

func NewApp() *App {
	st, err := config.Open()
	a := &App{sampler: netinfo.NewSampler(), store: st, storeErr: err}
	a.engine = engine.New(engineAdapters)
	return a
}

func engineAdapters() []engine.Adapter {
	var out []engine.Adapter
	for _, x := range netinfo.Addrs() {
		out = append(out, engine.Adapter{ID: x.ID, IP: x.IP, IsDefault: x.IsDefault})
	}
	return out
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if a.store != nil {
		if p := a.store.Snapshot().Settings.Preferred; p != "" {
			go netinfo.SetPreferred(p)
		}
	}
	a.applyRules()
}

func (a *App) shutdown(ctx context.Context) {
	a.engine.Stop()
}

// applyRules hands the saved rules to the routing engine.
func (a *App) applyRules() {
	if a.store == nil {
		return
	}
	c := a.store.Snapshot()
	cfg := engine.Config{On: !c.Settings.RoutingOff, BlockIfGone: c.Settings.BlockIfGone}
	for k, r := range c.Apps {
		cfg.Apps = append(cfg.Apps, engine.AppRule{Key: k, Name: r.Name, Adapter: r.Adapter, Down: r.DownKbps, Up: r.UpKbps})
	}
	for _, s := range c.Sites {
		if s.Adapter != "" || s.DownKbps > 0 || s.UpKbps > 0 {
			cfg.Sites = append(cfg.Sites, engine.SiteRule{ID: s.ID, Name: s.Name, Domains: s.Domains, Adapter: s.Adapter, Down: s.DownKbps, Up: s.UpKbps})
		}
	}
	a.engine.Apply(cfg)
}

func (a *App) needStore() error {
	if a.store == nil {
		return errors.New("settings are not available")
	}
	return nil
}

// SettingsProblem reports a problem reading the settings file, if any.
func (a *App) SettingsProblem() string {
	if a.storeErr != nil {
		return a.storeErr.Error()
	}
	return ""
}

/* ---------- Network ---------- */

// GetAdapters returns the PC's physical network adapters with live speed and
// the user's names for the networks they are on. The UI calls it about once
// a second; speed comes from the byte counters between two calls.
func (a *App) GetAdapters() ([]netinfo.Adapter, error) {
	list, err := a.sampler.Snapshot()
	if err != nil {
		return nil, err
	}
	if a.store != nil {
		names := a.store.Snapshot().Networks
		for i := range list {
			list[i].Nickname = names[list[i].NetworkKey]
		}
	}
	return list, nil
}

// RenameNetwork gives the network an adapter is connected to a name of the
// user's choice ("" goes back to the Wi-Fi name).
func (a *App) RenameNetwork(networkKey, name string) error {
	if err := a.needStore(); err != nil {
		return err
	}
	if networkKey == "" {
		return errors.New("this adapter is not connected to a network")
	}
	return a.store.SetNetworkName(networkKey, name)
}

/* ---------- Apps ---------- */

// AppEntry is one row of the Apps screen.
type AppEntry struct {
	apps.App
	Adapter  string `json:"adapter"`  // adapter GUID, "" = Default
	DownKbps int    `json:"downKbps"` // speed limits, 0 = none
	UpKbps   int    `json:"upKbps"`
	Missing  bool   `json:"missing"` // a saved rule whose program is not found now
}

// GetApps lists the programs with the adapter each one is assigned to.
func (a *App) GetApps() ([]AppEntry, error) {
	list, err := apps.List()
	if err != nil {
		return nil, err
	}
	rules := map[string]config.AppRule{}
	if a.store != nil {
		rules = a.store.Snapshot().Apps
	}
	out := make([]AppEntry, 0, len(list)+len(rules))
	seen := map[string]bool{}
	for _, p := range list {
		e := AppEntry{App: p}
		if r, ok := rules[p.Key]; ok {
			e.Adapter, e.DownKbps, e.UpKbps = r.Adapter, r.DownKbps, r.UpKbps
		}
		seen[p.Key] = true
		out = append(out, e)
	}
	for k, r := range rules {
		if !seen[k] {
			out = append(out, AppEntry{App: apps.App{Key: k, Name: r.Name, Exe: r.Exe, Installed: true}, Adapter: r.Adapter, DownKbps: r.DownKbps, UpKbps: r.UpKbps, Missing: true})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// GetAppIcon returns a program's icon as a PNG data URL ("" if none).
func (a *App) GetAppIcon(exe string) string {
	url, err := apps.Icon(exe)
	if err != nil {
		return ""
	}
	return url
}

// SetAppAdapter assigns a program to an adapter ("" = Default connection),
// keeping its speed limit.
func (a *App) SetAppAdapter(exe, name, adapterID string) error {
	if err := a.needStore(); err != nil {
		return err
	}
	k := apps.Key(exe)
	r := a.store.Snapshot().Apps[k]
	r.Name, r.Exe, r.Adapter = name, exe, adapterID
	if err := a.store.SetAppRule(k, r); err != nil {
		return err
	}
	a.applyRules()
	return nil
}

// SetAppLimit sets a program's download and upload limits in kbps (0 = none).
func (a *App) SetAppLimit(exe, name string, downKbps, upKbps int) error {
	if err := a.needStore(); err != nil {
		return err
	}
	if err := checkLimit(downKbps, upKbps); err != nil {
		return err
	}
	k := apps.Key(exe)
	r := a.store.Snapshot().Apps[k]
	r.Name, r.Exe, r.DownKbps, r.UpKbps = name, exe, downKbps, upKbps
	if err := a.store.SetAppRule(k, r); err != nil {
		return err
	}
	a.applyRules()
	return nil
}

func checkLimit(down, up int) error {
	if down < 0 || up < 0 || down > 1_000_000 || up > 1_000_000 {
		return errors.New("enter a limit between 0.1 and 1000 Mbps")
	}
	if down > 0 && down < 64 || up > 0 && up < 64 {
		return errors.New("the smallest limit is 0.1 Mbps")
	}
	return nil
}

/* ---------- Websites ---------- */

// GetSites returns the website rules.
func (a *App) GetSites() []config.SiteRule {
	if a.store == nil {
		return nil
	}
	s := a.store.Snapshot().Sites
	if s == nil {
		s = []config.SiteRule{}
	}
	return s
}

// GetPresets returns the ready-made website rules.
func (a *App) GetPresets() []engine.Preset {
	return engine.Presets
}

// AddSite adds a website rule from a preset name or a typed address.
func (a *App) AddSite(input, adapterID string) (config.SiteRule, error) {
	if err := a.needStore(); err != nil {
		return config.SiteRule{}, err
	}
	r := config.SiteRule{ID: newID(), Adapter: adapterID}
	for _, p := range engine.Presets {
		if strings.EqualFold(p.Name, strings.TrimSpace(input)) {
			r.Name, r.Domains = p.Name, append([]string(nil), p.Domains...)
		}
	}
	if r.Name == "" {
		d := engine.CleanDomain(input)
		if d == "" {
			return r, errors.New("enter a website address such as youtube.com")
		}
		r.Name, r.Domains = d, []string{d}
	}
	for _, s := range a.store.Snapshot().Sites {
		if strings.EqualFold(s.Name, r.Name) {
			return r, errors.New(r.Name + " is already in the list")
		}
	}
	if err := a.store.SetSite(r); err != nil {
		return r, err
	}
	a.applyRules()
	return r, nil
}

// SetSiteLimit sets a website's download and upload limits in kbps.
func (a *App) SetSiteLimit(id string, downKbps, upKbps int) error {
	if err := a.needStore(); err != nil {
		return err
	}
	if err := checkLimit(downKbps, upKbps); err != nil {
		return err
	}
	for _, s := range a.store.Snapshot().Sites {
		if s.ID == id {
			s.DownKbps, s.UpKbps = downKbps, upKbps
			if err := a.store.SetSite(s); err != nil {
				return err
			}
			a.applyRules()
			return nil
		}
	}
	return errors.New("that website rule no longer exists")
}

// SetSiteAdapter changes the adapter of a website rule.
func (a *App) SetSiteAdapter(id, adapterID string) error {
	if err := a.needStore(); err != nil {
		return err
	}
	for _, s := range a.store.Snapshot().Sites {
		if s.ID == id {
			s.Adapter = adapterID
			if err := a.store.SetSite(s); err != nil {
				return err
			}
			a.applyRules()
			return nil
		}
	}
	return errors.New("that website rule no longer exists")
}

// DeleteSite removes a website rule.
func (a *App) DeleteSite(id string) error {
	if err := a.needStore(); err != nil {
		return err
	}
	if err := a.store.DeleteSite(id); err != nil {
		return err
	}
	a.applyRules()
	return nil
}

func newID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

/* ---------- Activity and status ---------- */

// GetStatus says whether routing is working.
func (a *App) GetStatus() engine.Status {
	return a.engine.Status()
}

// GetActivity lists the connections Split Route is handling now.
func (a *App) GetActivity() []engine.Conn {
	c := a.engine.Conns()
	if c == nil {
		c = []engine.Conn{}
	}
	return c
}

/* ---------- Settings ---------- */

// SettingsView is the Settings screen's state.
type SettingsView struct {
	config.Settings
	Autostart bool `json:"autostart"`
}

func (a *App) GetSettings() SettingsView {
	v := SettingsView{Autostart: system.Autostart()}
	if a.store != nil {
		v.Settings = a.store.Snapshot().Settings
	}
	return v
}

// SaveSettings stores the settings and applies them.
func (a *App) SaveSettings(v SettingsView) error {
	if err := a.needStore(); err != nil {
		return err
	}
	old := a.store.Snapshot().Settings
	if err := a.store.SetSettings(v.Settings); err != nil {
		return err
	}
	if old.Preferred != v.Preferred {
		if err := netinfo.SetPreferred(v.Preferred); err != nil {
			return errors.New("could not change which adapter carries the normal internet: " + err.Error())
		}
	}
	if v.Autostart != system.Autostart() {
		if err := system.SetAutostart(v.Autostart); err != nil {
			return errors.New("could not change Start with Windows: " + err.Error())
		}
	}
	a.applyRules()
	return nil
}
