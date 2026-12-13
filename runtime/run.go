package runtime

import (
	"sync"
	"sync/atomic"
)

// Run represents a single execution's identity, heap measurements, and host metadata.
// Copying the pointer shares the same underlying Run state.
type Run struct {
	idOnce    sync.Once
	idVal     string
	metaMu    sync.Mutex
	metadata  Data
	heapBytes atomic.Uint64
	statsMu   sync.Mutex
	stats     HeapStats
}

// NewRun creates a Run with an optional explicit run id and initial metadata.
func NewRun(id string, metadata Data) *Run {
	r := &Run{
		idVal:    id,
		metadata: metadata.Copy(),
	}
	r.heapBytes.Store(unmeasuredHeapBytes)
	return r
}

// HeapBytes returns the last measured reachable heap bytes, or (0, false) if unmeasured.
func (r *Run) HeapBytes() (uint64, bool) {
	v := r.heapBytes.Load()
	if v == unmeasuredHeapBytes {
		return 0, false
	}
	return v, true
}

// SetHeapBytes records the latest measured reachable heap bytes.
func (r *Run) SetHeapBytes(bytes uint64) {
	// Clamp the measurement below the unmeasured marker and record it as the
	// latest heap size.
	if bytes >= unmeasuredHeapBytes {
		bytes = unmeasuredHeapBytes - 1
	}
	r.heapBytes.Store(bytes)
	r.statsMu.Lock()
	r.stats.ReachableBytes = bytes
	r.stats.Measurements++
	r.statsMu.Unlock()
}

// HeapStats returns a copy of the run's latest heap statistics.
func (r *Run) HeapStats() HeapStats {
	r.statsMu.Lock()
	defer r.statsMu.Unlock()
	return r.stats
}

// ID returns the run's identifier, lazily generating a random UUID if unset.
func (r *Run) ID() string {
	r.idOnce.Do(func() {
		if r.idVal == "" {
			r.idVal = randomRunID()
		}
	})
	return r.idVal
}

// Metadata returns a deep copy of the run's metadata.
func (r *Run) Metadata() Data {
	r.metaMu.Lock()
	defer r.metaMu.Unlock()
	return r.metadata.Copy()
}

// SetMetadata replaces the run's metadata.
func (r *Run) SetMetadata(metadata Data) {
	r.metaMu.Lock()
	r.metadata = metadata.Copy()
	r.metaMu.Unlock()
}

// UpdateMetadata mutates the run's metadata in place while holding its lock.
func (r *Run) UpdateMetadata(fn func(meta *Data)) {
	r.metaMu.Lock()
	defer r.metaMu.Unlock()
	fn(&r.metadata)
}
