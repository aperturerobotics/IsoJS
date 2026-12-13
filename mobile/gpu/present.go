package gpu

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	basegpu "github.com/aperturerobotics/isojs/gpu"
)

// Shown reports the outcome of a single Attached.Present attempt.
type Shown uint8

const (
	ShownYes Shown = iota
	ShownTimeout
	ShownHidden
	ShownOutdated
)

// CompositeAlphaMode describes how a native surface composites alpha.
type CompositeAlphaMode uint8

const (
	AlphaModeAuto CompositeAlphaMode = iota
	AlphaModeOpaque
	AlphaModePreMultiplied
	AlphaModePostMultiplied
	AlphaModeInherit
)

// SurfaceStatus reports the result of acquiring a surface's next drawable texture.
type SurfaceStatus uint8

const (
	SurfaceSuccess SurfaceStatus = iota
	SurfaceSuboptimal
	SurfaceTimeout
	SurfaceOccluded
	SurfaceOutdated
	SurfaceLost
	SurfaceValidation
)

// SurfaceConfig describes a configured native swapchain surface.
type SurfaceConfig struct {
	Width     uint32
	Height    uint32
	Format    string
	AlphaMode CompositeAlphaMode
	CopyDst   bool
}

// SurfaceCaps reports the formats, alpha modes, and usages a surface supports.
type SurfaceCaps struct {
	Formats    []string
	AlphaModes []CompositeAlphaMode
	CopyDst    bool
}

// PresentTexture represents a 2D GPU texture with size and format metadata.
type PresentTexture interface {
	Width() uint32
	Height() uint32
	Format() string
}

// PresentEncoder records copy or blit commands for one presentation.
type PresentEncoder interface {
	CopyTexture(src, dst PresentTexture, width, height uint32)
	BlitTexture(src, dst PresentTexture, format string, pipeline any)
	Finish() any
}

// PresentSurface is a driver-level swapchain surface bound to a GpuSurface.
type PresentSurface interface {
	Capabilities() SurfaceCaps
	Configure(cfg SurfaceConfig) error
	GetCurrentTexture() (PresentTexture, SurfaceStatus)
	Present(tex PresentTexture)
}

// PresentDevice abstracts the active GPU device and queue used by presentation.
type PresentDevice interface {
	MaxTextureDimension2D() uint32
	CreateSurface(native *GpuSurface) (PresentSurface, error)
	CreateBlitPipeline(format string) any
	CreateEncoder() PresentEncoder
	Submit(cmd any)
	IsLost() bool
}

// Frame is a canvas's newest rendered texture and the device generation that owns it.
type Frame struct {
	Texture PresentTexture
	Alpha   basegpu.AlphaMode
	Dev     *Dev
}

// Blit caches per-device-generation blit pipelines keyed by target texture format.
type Blit struct {
	generation uint64
	ready      bool
	pipelines  map[string]any
}

// Draw blits src into dst with format, rebuilding cached pipelines on device change.
func (b *Blit) Draw(dev *Dev, enc PresentEncoder, src, dst PresentTexture, format string) {
	// Rebuild pipeline cache whenever the device generation changes.
	if !b.ready || b.generation != dev.Generation {
		b.generation = dev.Generation
		b.ready = true
		b.pipelines = make(map[string]any)
	}
	pl, ok := b.pipelines[format]
	if !ok {
		pl = dev.Device.CreateBlitPipeline(format)
		b.pipelines[format] = pl
	}
	enc.BlitTexture(src, dst, format, pl)
}

type madeSurface struct {
	surface    PresentSurface
	configured bool
	config     SurfaceConfig
	generation uint64
	reqW, reqH uint32
	alpha      basegpu.AlphaMode
}

// Attached binds a GpuSurface to a target pixel size and lazily creates and
// configures its driver swapchain surface on presentation.
type Attached struct {
	native *GpuSurface
	width  uint32
	height uint32
	made   *madeSurface
}

// NewAttached creates an Attached surface at width x height physical pixels.
func NewAttached(native *GpuSurface, width, height uint32) *Attached {
	return &Attached{
		native: native,
		width:  width,
		height: height,
	}
}

// Resize updates the surface dimensions used from the next Present onward.
func (a *Attached) Resize(width, height uint32) {
	a.width = width
	a.height = height
}

// Present copies or blits frame into the attached surface, retrying once if
// the swapchain reports SurfaceOutdated.
func (a *Attached) Present(frame *Frame, blit *Blit) (Shown, error) {
	shown, err := a.tryPresent(frame, blit)
	if err == nil && shown == ShownOutdated {
		return a.tryPresent(frame, blit)
	}
	return shown, err
}

func (a *Attached) tryPresent(frame *Frame, blit *Blit) (Shown, error) {
	// Skip presentation when the view is not laid out yet.
	if a.width == 0 || a.height == 0 {
		return ShownHidden, nil
	}
	dev := frame.Dev
	if a.made == nil {
		surf, err := dev.Device.CreateSurface(a.native)
		if err != nil {
			return ShownHidden, fmt.Errorf("the surface can't be created: %w", err)
		}
		a.made = &madeSurface{surface: surf}
	}

	// Reconfigure whenever the device generation, requested size, or alpha changed.
	needConfig := !a.made.configured ||
		a.made.generation != dev.Generation ||
		a.made.reqW != a.width ||
		a.made.reqH != a.height ||
		a.made.alpha != frame.Alpha
	if needConfig {
		cfg, err := buildSurfaceConfig(a.made.surface.Capabilities(), dev, a.width, a.height, frame.Alpha)
		if err != nil {
			return ShownHidden, err
		}
		if err := a.made.surface.Configure(cfg); err != nil {
			if dev.Device.IsLost() {
				a.made = nil
				return ShownHidden, nil
			}
			return ShownHidden, fmt.Errorf("the surface can't be configured (%dx%d %s): %w", cfg.Width, cfg.Height, cfg.Format, err)
		}
		a.made.configured = true
		a.made.config = cfg
		a.made.generation = dev.Generation
		a.made.reqW = a.width
		a.made.reqH = a.height
		a.made.alpha = frame.Alpha
	}

	// Acquire the next swapchain texture and handle non-drawable states.
	target, status := a.made.surface.GetCurrentTexture()
	switch status {
	case SurfaceSuccess, SurfaceSuboptimal:
	case SurfaceTimeout:
		return ShownTimeout, nil
	case SurfaceOccluded:
		return ShownHidden, nil
	case SurfaceOutdated:
		a.made.configured = false
		return ShownOutdated, nil
	case SurfaceLost:
		a.made = nil
		return ShownHidden, fmt.Errorf("the surface was lost")
	case SurfaceValidation:
		if dev.Device.IsLost() {
			return ShownHidden, nil
		}
		return ShownHidden, fmt.Errorf("the surface's texture can't be had")
	}

	// Fast-path direct copy when size, format, and usage match; otherwise blit.
	enc := dev.Device.CreateEncoder()
	cfg := a.made.config
	sameSize := frame.Texture.Width() == cfg.Width && frame.Texture.Height() == cfg.Height
	if sameSize && cfg.Format == frame.Texture.Format() && cfg.CopyDst {
		enc.CopyTexture(frame.Texture, target, cfg.Width, cfg.Height)
	} else {
		blit.Draw(dev, enc, frame.Texture, target, cfg.Format)
	}
	dev.Device.Submit(enc.Finish())
	a.made.surface.Present(target)
	return ShownYes, nil
}

func selectAlphaMode(modes []CompositeAlphaMode, alpha basegpu.AlphaMode) CompositeAlphaMode {
	var want []CompositeAlphaMode
	if alpha == basegpu.AlphaOpaque {
		want = []CompositeAlphaMode{AlphaModeOpaque, AlphaModeInherit, AlphaModeAuto}
	} else {
		want = []CompositeAlphaMode{AlphaModePreMultiplied, AlphaModePostMultiplied, AlphaModeInherit, AlphaModeAuto}
	}
	for _, m := range want {
		if slices.Contains(modes, m) {
			return m
		}
	}
	return AlphaModeAuto
}

func clampDimensions(width, height, maxDim uint32) (uint32, uint32) {
	if maxDim == 0 {
		maxDim = 1
	}
	longSide := width
	if height > longSide {
		longSide = height
	}
	if longSide <= maxDim {
		return width, height
	}
	fit := func(side uint32) uint32 {
		scaled := (uint64(side) * uint64(maxDim)) / uint64(longSide)
		if scaled < 1 {
			return 1
		}
		if scaled > uint64(maxDim) {
			return maxDim
		}
		return uint32(scaled)
	}
	return fit(width), fit(height)
}

func buildSurfaceConfig(caps SurfaceCaps, dev *Dev, width, height uint32, alpha basegpu.AlphaMode) (SurfaceConfig, error) {
	// Clamp oversized surfaces while preserving aspect ratio.
	w, h := clampDimensions(width, height, dev.Device.MaxTextureDimension2D())

	// Pick the canvas format, else an 8-bit non-sRGB format, else first available.
	format := ""
	for _, pref := range []string{dev.Format, "bgra8unorm", "rgba8unorm"} {
		if pref != "" && slices.Contains(caps.Formats, pref) {
			format = pref
			break
		}
	}
	if format == "" {
		for _, f := range caps.Formats {
			if !strings.HasSuffix(f, "-srgb") {
				format = f
				break
			}
		}
	}
	if format == "" && len(caps.Formats) > 0 {
		format = caps.Formats[0]
	}
	if format == "" {
		return SurfaceConfig{}, fmt.Errorf("the surface takes no format")
	}

	return SurfaceConfig{
		Width:     w,
		Height:    h,
		Format:    format,
		AlphaMode: selectAlphaMode(caps.AlphaModes, alpha),
		CopyDst:   caps.CopyDst,
	}, nil
}

type surfaceSlot struct {
	mu       sync.Mutex
	attached *Attached
}

type pendingAttach struct {
	surface *GpuSurface
	width   uint32
	height  uint32
}

// PresentFailure records a background presentation failure for a canvas key.
type PresentFailure struct {
	Key    string
	Reason string
}

// Surfaces coordinates per-canvas attached surfaces and presents published
// frames on a dedicated background goroutine.
type Surfaces struct {
	mu        sync.Mutex
	cond      *sync.Cond
	slots     map[string]*surfaceSlot
	latest    map[string]Frame
	dirty     map[string]struct{}
	attaching map[string]pendingAttach
	started   bool
	stopped   bool
	done      chan struct{}

	failMu sync.Mutex
	failed []PresentFailure
}

// NewSurfaces creates a Surfaces coordinator.
func NewSurfaces() *Surfaces {
	s := &Surfaces{
		slots:     make(map[string]*surfaceSlot),
		latest:    make(map[string]Frame),
		dirty:     make(map[string]struct{}),
		attaching: make(map[string]pendingAttach),
		done:      make(chan struct{}),
	}
	s.cond = sync.NewCond(&s.mu)
	return s
}

// Attach binds or resizes a native surface for canvas key without blocking on
// an in-progress presentation.
func (s *Surfaces) Attach(key string, surface *GpuSurface, width, height uint32) {
	// Register or defer attachment and start the presenter goroutine lazily.
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	if _, exists := s.slots[key]; exists {
		s.attaching[key] = pendingAttach{surface: surface, width: width, height: height}
	} else {
		s.slots[key] = &surfaceSlot{attached: NewAttached(surface, width, height)}
	}
	s.dirty[key] = struct{}{}
	if !s.started {
		s.started = true
		go s.presentLoop()
	}
	s.mu.Unlock()
	s.cond.Signal()
}

// Publish records the newest rendered Frame for canvas key and wakes the presenter.
func (s *Surfaces) Publish(key string, frame Frame) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.latest[key] = frame
	if _, hasSlot := s.slots[key]; hasSlot {
		s.dirty[key] = struct{}{}
	}
	s.mu.Unlock()
	s.cond.Signal()
}

// Detach removes key's attached surface, waiting only for any active present on key.
func (s *Surfaces) Detach(key string) {
	s.mu.Lock()
	slot := s.slots[key]
	delete(s.slots, key)
	delete(s.attaching, key)
	delete(s.dirty, key)
	s.mu.Unlock()
	if slot != nil {
		slot.mu.Lock()
		slot.attached = nil
		slot.mu.Unlock()
	}
}

// Remove forgets canvas key's latest frame and pending present after the program drops the
// canvas; an attached surface stays until Detach.
func (s *Surfaces) Remove(key string) {
	s.mu.Lock()
	delete(s.latest, key)
	delete(s.dirty, key)
	s.mu.Unlock()
}

// Failures returns and clears all accumulated background presentation errors.
func (s *Surfaces) Failures() []PresentFailure {
	s.failMu.Lock()
	out := s.failed
	s.failed = nil
	s.failMu.Unlock()
	return out
}

// Stop halts the background presenter goroutine and releases all attached surfaces.
func (s *Surfaces) Stop() {
	// Mark stopped, drain slots, wake the presenter, and release each slot.
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	started := s.started
	slots := make([]*surfaceSlot, 0, len(s.slots))
	for _, sl := range s.slots {
		slots = append(slots, sl)
	}
	clear(s.slots)
	clear(s.latest)
	clear(s.attaching)
	clear(s.dirty)
	s.mu.Unlock()

	s.cond.Broadcast()
	if started {
		<-s.done
	}
	for _, sl := range slots {
		sl.mu.Lock()
		sl.attached = nil
		sl.mu.Unlock()
	}
}

type workItem struct {
	key       string
	slot      *surfaceSlot
	frame     Frame
	attaching *pendingAttach
}

func (s *Surfaces) nextWork() ([]workItem, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		if s.stopped {
			return nil, false
		}
		var work []workItem
		for key := range s.dirty {
			slot, hasSlot := s.slots[key]
			frame, hasFrame := s.latest[key]
			if !hasSlot || !hasFrame {
				continue
			}
			delete(s.dirty, key)
			var att *pendingAttach
			if pending, ok := s.attaching[key]; ok {
				cp := pending
				att = &cp
				delete(s.attaching, key)
			}
			work = append(work, workItem{key: key, slot: slot, frame: frame, attaching: att})
		}
		if len(work) > 0 {
			return work, true
		}
		s.cond.Wait()
	}
}

func (s *Surfaces) presentLoop() {
	// Continuously present ready dirty canvases until Stop is called.
	defer close(s.done)
	var blit Blit
	for {
		work, ok := s.nextWork()
		if !ok {
			return
		}
		for _, item := range work {
			s.presentOne(item, &blit)
		}
	}
}

func (s *Surfaces) presentOne(item workItem, blit *Blit) {
	// Apply deferred attach/resize, present the frame, and record timeout or error.
	item.slot.mu.Lock()
	if item.attaching != nil {
		if item.slot.attached != nil && item.slot.attached.native == item.attaching.surface {
			item.slot.attached.Resize(item.attaching.width, item.attaching.height)
		} else {
			item.slot.attached = NewAttached(item.attaching.surface, item.attaching.width, item.attaching.height)
		}
	}
	if item.slot.attached == nil {
		item.slot.mu.Unlock()
		return
	}
	shown, err := item.slot.attached.Present(&item.frame, blit)
	if err != nil {
		item.slot.attached = nil
		item.slot.mu.Unlock()
		s.failMu.Lock()
		s.failed = append(s.failed, PresentFailure{Key: item.key, Reason: err.Error()})
		s.failMu.Unlock()
		return
	}
	item.slot.mu.Unlock()
	if shown == ShownTimeout {
		// A timed-out present tries again unless the canvas was removed meanwhile.
		s.mu.Lock()
		if _, live := s.latest[item.key]; live && !s.stopped {
			s.dirty[item.key] = struct{}{}
		}
		s.mu.Unlock()
		s.cond.Signal()
	}
}
