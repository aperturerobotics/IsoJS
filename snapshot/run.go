package snapshot

import (
	"sync"
)

// Run holds per-run metadata and identifier shared with extensions and snapshots.
type Run struct {
	// ID is the run identifier.
	ID       string
	mu       sync.Mutex
	metadata Data
}

// UpdateMetadata runs fn under the run's metadata lock and returns its result.
func (r *Run) UpdateMetadata(fn func(m *Data)) {
	// Invoke callback while holding the metadata mutex.
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	fn(&r.metadata)
}

// SetMetadata replaces the run's metadata.
func (r *Run) SetMetadata(d Data) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.metadata = d
}

// Metadata returns a copy of the run's metadata.
func (r *Run) Metadata() Data {
	if r == nil {
		return Data{Kind: DataNull}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.metadata
}
