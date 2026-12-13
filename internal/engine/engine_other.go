//go:build !windows

package engine

// Engine does nothing outside Windows.
type Engine struct{ status Status }

func New(adapters func() []Adapter) *Engine { return &Engine{} }
func (e *Engine) Apply(cfg Config)          { e.status = Status{Error: "Split Route runs on Windows only"} }
func (e *Engine) Stop()                     {}
func (e *Engine) Status() Status            { return e.status }
func (e *Engine) Conns() []Conn             { return nil }
