package main

import (
	"context"

	"github.com/gamaethigethisara/split-route/internal/netinfo"
)

// App is the object the UI talks to (bound to window.go.main.App).
type App struct {
	ctx     context.Context
	sampler *netinfo.Sampler
}

func NewApp() *App {
	return &App{sampler: netinfo.NewSampler()}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

// GetAdapters returns the PC's physical network adapters with live speed.
// The UI calls it about once a second; speed is worked out from the byte
// counters between two calls.
func (a *App) GetAdapters() ([]netinfo.Adapter, error) {
	return a.sampler.Snapshot()
}
