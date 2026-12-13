package gpu

import (
	"sync/atomic"
	"time"
)

// Watch tracks completion of GPU work submitted prior to WatchSubmits.
type Watch struct {
	done    atomic.Bool
	started time.Time
}

// Done reports whether the watched GPU work has finished or the device was lost.
func (w *Watch) Done(dev *Dev) bool {
	return dev == nil || dev.IsLost() || w.done.Load()
}

// Complete marks the watched work as finished, recording its GPU time the first time.
func (w *Watch) Complete() {
	if !w.done.Swap(true) && !w.started.IsZero() {
		recordSubmitTime(float64(time.Since(w.started).Microseconds()) / 1000)
	}
}
