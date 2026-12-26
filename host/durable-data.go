package host

import (
	"sync/atomic"
)

// DurableData holds a durable call's data once Start returned it, until it
// finishes.
type DurableData struct {
	data atomic.Pointer[HostValue]
}

// Set records the call's data.
func (d *DurableData) Set(v *HostValue) {
	d.data.Store(v)
}

// Get returns the call's data, or nil before it started or once it finished.
func (d *DurableData) Get() *HostValue {
	return d.data.Load()
}

// Take removes and returns the call's data.
func (d *DurableData) Take() *HostValue {
	return d.data.Swap(nil)
}
