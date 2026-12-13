package gpu

import (
	"sync"

	"github.com/aperturerobotics/isojs/core"
	basegpu "github.com/aperturerobotics/isojs/gpu"
)

const (
	// DefaultCanvasFormat is the fallback texture format when no device is ready.
	DefaultCanvasFormat = "rgba8unorm"
	// MaxCanvasDimension is the maximum clamped canvas width or height.
	MaxCanvasDimension uint32 = 8192
)

// Arg is a single decoded GPU command argument in a batch.
type Arg struct {
	Tag   string
	Value any
}

// Stops indicates which canvases a GpuError halted.
type Stops struct {
	All      bool
	Canvases []string
}

// GpuError is an error returned by the GPU replay engine.
type GpuError struct {
	Kind     GpuErrorKind
	Message  string
	Canvases Stops
}

// Error implements error.
func (e *GpuError) Error() string { return e.Message }

// SavedStop records a single persisted canvas stop for snapshot restoration.
type SavedStop struct {
	Kind    GpuErrorKind
	Message string
}

// SavedStops records all persisted stops for a run's snapshot.
type SavedStops struct {
	All      *SavedStop
	Canvases map[string]SavedStop
}

// Clone returns a deep copy of SavedStops.
func (s SavedStops) Clone() SavedStops {
	// Copy optional all-canvases stop and per-canvas map.
	out := SavedStops{}
	if s.All != nil {
		cp := *s.All
		out.All = &cp
	}
	if len(s.Canvases) > 0 {
		out.Canvases = make(map[string]SavedStop, len(s.Canvases))
		for k, v := range s.Canvases {
			out.Canvases[k] = v
		}
	}
	return out
}

// CanvasTexture describes the latest rendered texture for a canvas key.
type CanvasTexture struct {
	Version uint64
	Alpha   basegpu.AlphaMode
	Texture PresentTexture
}

// LossListener receives asynchronous device loss, replacement, and hang-poll ticks.
type LossListener interface {
	Lost(reason, message string)
	Replaced()
	Tick()
}

// DeviceManager abstracts the process-wide GPU device lifecycle for LiveGpu.
type DeviceManager interface {
	Prepare()
	Subscribe(listener LossListener)
	Ready() (dev *Dev, errMsg string, isReady bool)
	Get() (*Dev, error)
	Current() *Dev
	Format() (string, error)
	WatchSubmit(dev *Dev) *Watch
	Poll(dev *Dev, wait bool)
	Settle(dev *Dev, watch *Watch, interrupted func() bool)
}

// GpuEngine is the per-run GPU command replayer.
type GpuEngine interface {
	PreferredFormat() string
	LastHandle() uint64
	SavedStops() SavedStops
	Restored(last uint64)
	RestoreStops(stops SavedStops)
	Reset(dev *Dev) *GpuError
	Apply(ops []Arg, bytes []byte) *GpuError
	ShapeError(ops []Arg, message string) *GpuError
	EndFrame()
	Remove(key string)
	Resize(key string, width, height uint32)
	Error(key string) *GpuError
	Canvas(key string) *CanvasTexture
	Lost()
	Poll() *GpuError
}

// LiveContext connects LiveGpu back to the owning live run and host handler.
type LiveContext interface {
	Deliver(message core.HostValue)
	Wake()
	Interrupted() bool
	PostLocation() *core.Location
	OnGpuCanvas(key *string, state GpuCanvasState)
}

// SurfaceManager manages attached native surfaces and their presented frames.
type SurfaceManager struct {
	mu       sync.Mutex
	attached map[string]attachedSurface
	frames   map[string]Frame
	failures []surfaceFailure
	stats    GpuStats
	pixels   map[string]pixelBuffer
}

type attachedSurface struct {
	surface *GpuSurface
	width   uint32
	height  uint32
}

type surfaceFailure struct {
	key string
	why string
}

type pixelBuffer struct {
	width  uint32
	height uint32
	data   []byte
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
	defer m.mu.Unlock()
	return m.stats
}

// Pixels returns readback pixels for canvas key if available.
func (m *SurfaceManager) Pixels(key string) (uint32, uint32, []byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	buf, ok := m.pixels[key]
	if !ok {
		return 0, 0, nil, false
	}
	cp := append([]byte(nil), buf.data...)
	return buf.width, buf.height, cp, true
}

// ClampSize clamps canvas dimensions to [1, MaxCanvasDimension].
func ClampSize(width, height uint32) (uint32, uint32) {
	if width < 1 {
		width = 1
	}
	if width > MaxCanvasDimension {
		width = MaxCanvasDimension
	}
	if height < 1 {
		height = 1
	}
	if height > MaxCanvasDimension {
		height = MaxCanvasDimension
	}
	return width, height
}
