package gpu

import (
	"sync"
)

// SurfaceManager manages attached native surfaces and their presented frames.
type SurfaceManager struct {
	mu       sync.Mutex
	attached map[string]attachedSurface
	frames   map[string]Frame
	failures []surfaceFailure
	stats    GpuStats
	pixels   map[string]pixelBuffer
}

// NewSurfaceManager constructs an empty SurfaceManager.
func NewSurfaceManager() *SurfaceManager {
	return &SurfaceManager{
		attached: make(map[string]attachedSurface),
		frames:   make(map[string]Frame),
		pixels:   make(map[string]pixelBuffer),
	}
}

// Attach registers or resizes a host surface for canvas key.
func (m *SurfaceManager) Attach(key string, surface *GpuSurface, width, height uint32) {
	m.mu.Lock()
	m.attached[key] = attachedSurface{surface: surface, width: width, height: height}
	m.mu.Unlock()
}

// Detach unregisters a host surface for canvas key.
func (m *SurfaceManager) Detach(key string) {
	m.mu.Lock()
	delete(m.attached, key)
	delete(m.frames, key)
	m.mu.Unlock()
}

// Remove forgets canvas key's presented frame after the program drops the canvas, so the frame
// is neither retained nor shown again; an attached surface stays until the host detaches it.
func (m *SurfaceManager) Remove(key string) {
	m.mu.Lock()
	delete(m.frames, key)
	m.mu.Unlock()
}

// Present records a new frame for canvas key.
func (m *SurfaceManager) Present(key string, frame Frame) {
	m.mu.Lock()
	m.frames[key] = frame
	m.mu.Unlock()
}

// RecordPresent records one canvas presentation taking elapsedUs microseconds.
func (m *SurfaceManager) RecordPresent(elapsedUs float64) {
	m.mu.Lock()
	m.stats.Presented(elapsedUs)
	m.mu.Unlock()
}

// Clear drops all currently presented frames (e.g., on device loss).
func (m *SurfaceManager) Clear() {
	m.mu.Lock()
	clear(m.frames)
	m.mu.Unlock()
}

// Stop releases all surfaces and frames when a run ends.
func (m *SurfaceManager) Stop() {
	// Drop the attached surfaces, frames and queued failures.
	m.mu.Lock()
	clear(m.attached)
	clear(m.frames)
	m.failures = nil
	m.mu.Unlock()
}

// RecordFailure queues a surface presentation failure to be reported on the run's thread.
func (m *SurfaceManager) RecordFailure(key, why string) {
	m.mu.Lock()
	m.failures = append(m.failures, surfaceFailure{key: key, why: why})
	m.mu.Unlock()
}

// DrainFailures returns and clears all pending surface failures.
func (m *SurfaceManager) DrainFailures() []surfaceFailure {
	// Take the queued failures and leave the queue empty.
	m.mu.Lock()
	out := m.failures
	m.failures = nil
	m.mu.Unlock()
	return out
}

// RecordReplay records batch replay timing statistics.
func (m *SurfaceManager) RecordReplay(elapsedUs float64) {
	m.mu.Lock()
	m.stats.Replayed(elapsedUs)
	m.mu.Unlock()
}

// Stats returns a snapshot of the surface manager's counters.
func (m *SurfaceManager) Stats() GpuStats {
	m.mu.Lock()
	st := m.stats
	m.mu.Unlock()
	return st
}

// Pixels returns readback pixels for canvas key if available.
func (m *SurfaceManager) Pixels(key string) (uint32, uint32, []byte, bool) {
	// Copy the key's pixels so the caller does not share the buffer.
	m.mu.Lock()
	buf, ok := m.pixels[key]
	if !ok {
		m.mu.Unlock()
		return 0, 0, nil, false
	}
	cp := append([]byte(nil), buf.data...)
	m.mu.Unlock()
	return buf.width, buf.height, cp, true
}
