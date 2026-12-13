package main

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/gamaethigethisara/split-route/internal/apps"
	"github.com/gamaethigethisara/split-route/internal/config"
	"github.com/gamaethigethisara/split-route/internal/netinfo"
)

// App is the object the UI talks to (bound to window.go.main.App).
type App struct {
	ctx      context.Context
	sampler  *netinfo.Sampler
	store    *config.Store
	storeErr error
}

func NewApp() *App {
	st, err := config.Open()
	return &App{sampler: netinfo.NewSampler(), store: st, storeErr: err}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

// SettingsProblem reports a problem reading the settings file, if any.
func (a *App) SettingsProblem() string {
	if a.storeErr != nil {
		return a.storeErr.Error()
	}
	return ""
}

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
	if a.store == nil {
		return errors.New("settings are not available")
	}
	if networkKey == "" {
		return errors.New("this adapter is not connected to a network")
	}
	return a.store.SetNetworkName(networkKey, name)
}

// AppEntry is one row of the Apps screen.
type AppEntry struct {
	apps.App
	Adapter string `json:"adapter"` // adapter GUID, "" = Default
	Missing bool   `json:"missing"` // a saved rule whose program is not found now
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
			e.Adapter = r.Adapter
		}
		seen[p.Key] = true
		out = append(out, e)
	}
	for k, r := range rules {
		if !seen[k] {
			out = append(out, AppEntry{App: apps.App{Key: k, Name: r.Name, Exe: r.Exe}, Adapter: r.Adapter, Missing: true})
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

// SetAppAdapter assigns a program to an adapter ("" = Default connection).
func (a *App) SetAppAdapter(exe, name, adapterID string) error {
	if a.store == nil {
		return errors.New("settings are not available")
	}
	return a.store.SetAppRule(apps.Key(exe), config.AppRule{Name: name, Exe: exe, Adapter: adapterID})
}
