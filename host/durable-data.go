package host

import (
	"sync"
)

// DurableData holds a durable call's data once Start returned it, until it
// finishes.
type DurableData struct {
	mu   sync.Mutex
	data *HostValue
}

// Set records the call's data.
func (d *DurableData) Set(v *HostValue) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.data = v
}

// Get returns the call's data, or nil before it started or once it finished.
func (d *DurableData) Get() *HostValue {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.data
}

// Take removes and returns the call's data.
func (d *DurableData) Take() *HostValue {
	// Take the data under the lock, leaving nil so it is handed out once.
	d.mu.Lock()
	defer d.mu.Unlock()
	v := d.data
	d.data = nil
	return v
}
