package gpu

import (
	"sync/atomic"
)

// Dev is a made GPU device: its adapter and backend, its generation (counting replacements
// after losses), its canvas texture format, the presentation device behind it, and the
// factory for per-run replay engines on it.
type Dev struct {
	Adapter    string
	Backend    Backend
	Format     string
	Generation uint64
	Limits     Limits
	MadeMs     float64
	Device     PresentDevice
	Engine     func(format string) (GpuEngine, error)

	manager   *Manager
	destroyed atomic.Bool
	lost      atomic.Bool
}

// IsLost reports whether this device has been marked lost.
func (d *Dev) IsLost() bool {
	return d.lost.Load()
}

// Destroy destroys the device, as a driver reset would; the loss is told at the next Poll.
func (d *Dev) Destroy() {
	d.destroyed.Store(true)
}

// Poll processes the device's completions, telling of a loss if it was destroyed. It reports
// whether work is still queued; wait blocks until none is.
func (d *Dev) Poll(wait bool) bool {
	if d.destroyed.Load() && !d.lost.Load() && d.manager != nil {
		d.manager.NotifyLost(d.Generation, "destroyed", "the device was destroyed")
	}
	return false
}
