package mobilegpu

import (
	"fmt"
	"sync"
	"time"

	"github.com/aperturerobotics/isojs/gpu"
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

// Shown describes the outcome of presenting a Frame into an Attached surface.
type Shown uint8

const (
	ShownYes Shown = iota
	ShownTimeout
	ShownHidden
	ShownOutdated
)

// CompositeAlphaMode selects how a swapchain composites transparent pixels.
type CompositeAlphaMode uint8

const (
	CompositeAlphaAuto CompositeAlphaMode = iota
	CompositeAlphaOpaque
	CompositeAlphaPreMultiplied
	CompositeAlphaPostMultiplied
	CompositeAlphaInherit
)

// SurfaceTextureStatus classifies the result of acquiring the next swapchain texture.
type SurfaceTextureStatus uint8

const (
	SurfaceTextureSuccess SurfaceTextureStatus = iota
	SurfaceTextureSuboptimal
	SurfaceTextureTimeout
	SurfaceTextureOccluded
	SurfaceTextureOutdated
	SurfaceTextureLost
	SurfaceTextureValidation
)

// SurfaceUsageFlags is a bitmask of swapchain texture usages.
type SurfaceUsageFlags uint32

const (
	SurfaceUsageRenderAttachment SurfaceUsageFlags = 1 << iota
	SurfaceUsageCopyDst
)

// SurfaceCapabilities describes formats, alpha modes, and usages a surface supports.
type SurfaceCapabilities struct {
	Formats    []wgpu.TextureFormat
	AlphaModes []CompositeAlphaMode
	Usages     SurfaceUsageFlags
}

// SurfaceConfig describes a configured swapchain.
type SurfaceConfig struct {
	Usage                      SurfaceUsageFlags
	Format                     wgpu.TextureFormat
	Width                      uint32
	Height                     uint32
	AlphaMode                  CompositeAlphaMode
	DesiredMaximumFrameLatency uint32
}

// SurfaceTexture is one acquired swapchain drawable.
type SurfaceTexture struct {
	Texture wgpu.Texture
}

// SurfaceBackend abstracts the underlying GPU swapchain created from a GpuSurface.
type SurfaceBackend interface {
	Capabilities() SurfaceCapabilities
	Configure(cfg SurfaceConfig)
	GetCurrentTexture() (SurfaceTextureStatus, *SurfaceTexture)
	Present(target *SurfaceTexture)
	Close()
}

// SurfaceFactory creates a SurfaceBackend for a native GpuSurface.
type SurfaceFactory interface {
	CreateSurface(native *GpuSurface) (SurfaceBackend, error)
}

// Dev represents a shared GPU device generation used by a run's canvases.
type Dev struct {
	Generation            uint64
	Format                wgpu.TextureFormat
	MaxTextureDimension2D uint32
	Device                wgpu.Device
	Queue                 wgpu.Queue
	Factory               SurfaceFactory
	PollAlive             func(wait bool) bool
	OnSubmitLock          func() func()
}

// DeviceProvider supplies the currently active Dev generation.
type DeviceProvider interface {
	Current() *Dev
}

// Frame is a canvas's newest rendered texture and its device generation.
type Frame struct {
	Texture wgpu.Texture
	Alpha   gpu.AlphaMode
	Dev     *Dev
}

type madeSurface struct {
	surface   SurfaceBackend
	hasConfig bool
	config    SurfaceConfig
	gen       uint64
	askedW    uint32
	askedH    uint32
	alpha     gpu.AlphaMode
}

// Attached holds a native GpuSurface attached to a canvas, lazily creating and
// configuring its swapchain on first presentation.
type Attached struct {
	native   *GpuSurface
	width    uint32
	height   uint32
	surface  *madeSurface
	provider DeviceProvider
}

// NewAttached creates an Attached surface at width x height physical pixels.
func NewAttached(native *GpuSurface, width, height uint32) *Attached {
	return &Attached{
		native: native,
		width:  width,
		height: height,
	}
}

// Resize updates the target physical pixel dimensions for subsequent presents.
func (a *Attached) Resize(width, height uint32) {
	a.width = width
	a.height = height
}

// Close releases any created swapchain surface.
func (a *Attached) Close() {
	if a.surface != nil {
		a.surface.surface.Close()
		a.surface = nil
	}
}

// Present copies or blits frame into the attached surface's next texture.
func (a *Attached) Present(frame *Frame, blit *Blit) (Shown, error) {
	dev := frame.Dev.Device
	validation := dev.PushErrorScope(wgpu.ErrorFilterValidation)
	memory := dev.PushErrorScope(wgpu.ErrorFilterOutOfMemory)
	internal := dev.PushErrorScope(wgpu.ErrorFilterInternal)

	shown, err := a.tryPresent(frame, blit)
	if err == nil && shown == ShownOutdated {
		// Retry once when the surface reported outdated configuration.
		shown, err = a.tryPresent(frame, blit)
	}

	intErr := internal.Pop()
	memErr := memory.Pop()
	valErr := validation.Pop()
	var first *wgpu.DeviceError
	if intErr != nil {
		first = intErr
	} else if memErr != nil {
		first = memErr
	} else if valErr != nil {
		first = valErr
	}
	if first != nil {
		if a.surface != nil {
			a.surface.hasConfig = false
		}
		return ShownHidden, fmt.Errorf("the surface failed: %s", first.Message)
	}
	return shown, err
}

func (a *Attached) isDeviceLost(dev *Dev) bool {
	if a.provider != nil {
		cur := a.provider.Current()
		if cur == nil || cur.Generation != dev.Generation {
			return true
		}
	}
	if dev.PollAlive != nil && !dev.PollAlive(false) {
		return true
	}
	return false
}

func (a *Attached) tryPresent(frame *Frame, blit *Blit) (Shown, error) {
	// Zero-sized surfaces are not laid out yet.
	if a.width == 0 || a.height == 0 {
		return ShownHidden, nil
	}
	dev := frame.Dev

	// Recreate the swapchain if it was configured on an older device generation.
	if a.surface != nil && a.surface.hasConfig && a.surface.gen != dev.Generation {
		a.surface.surface.Close()
		a.surface = nil
	}
	if a.surface == nil {
		sb, err := dev.Factory.CreateSurface(a.native)
		if err != nil {
			return ShownHidden, fmt.Errorf("the surface can't be used: %w", err)
		}
		a.surface = &madeSurface{surface: sb}
	}

	// Reconfigure only when generation, requested size, or alpha mode changed.
	configured := a.surface.hasConfig &&
		a.surface.gen == dev.Generation &&
		a.surface.askedW == a.width &&
		a.surface.askedH == a.height &&
		a.surface.alpha == frame.Alpha

	if !configured {
		cfg, err := configureSurface(a.surface.surface, dev, a.width, a.height, frame.Alpha)
		if err != nil {
			return ShownHidden, err
		}
		valScope := dev.Device.PushErrorScope(wgpu.ErrorFilterValidation)
		memScope := dev.Device.PushErrorScope(wgpu.ErrorFilterOutOfMemory)
		intScope := dev.Device.PushErrorScope(wgpu.ErrorFilterInternal)
		var unlock func()
		if dev.OnSubmitLock != nil {
			unlock = dev.OnSubmitLock()
		}
		a.surface.surface.Configure(cfg)
		if unlock != nil {
			unlock()
		}
		intErr := intScope.Pop()
		memErr := memScope.Pop()
		valErr := valScope.Pop()
		var cfgErr *wgpu.DeviceError
		if intErr != nil {
			cfgErr = intErr
		} else if memErr != nil {
			cfgErr = memErr
		} else if valErr != nil {
			cfgErr = valErr
		}
		if cfgErr != nil {
			if a.isDeviceLost(dev) {
				a.surface.surface.Close()
				a.surface = nil
				return ShownHidden, nil
			}
			return ShownHidden, fmt.Errorf(
				"the surface can't be configured (%dx%d %s): %s",
				cfg.Width, cfg.Height, cfg.Format, cfgErr.Message,
			)
		}
		a.surface.config = cfg
		a.surface.hasConfig = true
		a.surface.gen = dev.Generation
		a.surface.askedW = a.width
		a.surface.askedH = a.height
		a.surface.alpha = frame.Alpha
	}

	cfg := a.surface.config
	status, target := a.surface.surface.GetCurrentTexture()
	switch status {
	case SurfaceTextureSuccess, SurfaceTextureSuboptimal:
	case SurfaceTextureTimeout:
		return ShownTimeout, nil
	case SurfaceTextureOccluded:
		return ShownHidden, nil
	case SurfaceTextureOutdated:
		a.surface.hasConfig = false
		return ShownOutdated, nil
	case SurfaceTextureLost:
		a.surface.surface.Close()
		a.surface = nil
		return ShownHidden, fmt.Errorf("the surface was lost")
	case SurfaceTextureValidation:
		if a.isDeviceLost(dev) {
			return ShownHidden, nil
		}
		return ShownHidden, fmt.Errorf("the surface's texture can't be had")
	}

	// Copy directly when size, format, and COPY_DST match; otherwise blit scaled.
	encoder := dev.Device.CreateCommandEncoder()
	srcSize := frame.Texture.Size()
	sameSize := srcSize.Width == cfg.Width && srcSize.Height == cfg.Height
	if sameSize && cfg.Format == frame.Texture.Format() && (cfg.Usage&SurfaceUsageCopyDst) != 0 {
		encoder.CopyTextureToTexture(
			wgpu.TexelCopyTextureInfo{Texture: frame.Texture},
			wgpu.TexelCopyTextureInfo{Texture: target.Texture},
			srcSize,
		)
	} else {
		blit.Draw(dev, encoder, frame.Texture, target.Texture, cfg.Format)
	}

	var unlock func()
	if dev.OnSubmitLock != nil {
		unlock = dev.OnSubmitLock()
	}
	dev.Queue.Submit([]wgpu.CommandBuffer{encoder.Finish()})
	a.surface.surface.Present(target)
	if unlock != nil {
		unlock()
	}
	return ShownYes, nil
}

func selectAlphaMode(modes []CompositeAlphaMode, alpha gpu.AlphaMode) CompositeAlphaMode {
	var want []CompositeAlphaMode
	if alpha == gpu.AlphaOpaque {
		want = []CompositeAlphaMode{CompositeAlphaOpaque, CompositeAlphaInherit, CompositeAlphaAuto}
	} else {
		want = []CompositeAlphaMode{CompositeAlphaPreMultiplied, CompositeAlphaPostMultiplied, CompositeAlphaInherit, CompositeAlphaAuto}
	}
	for _, w := range want {
		for _, m := range modes {
			if m == w {
				return w
			}
		}
	}
	return CompositeAlphaAuto
}

func configureSurface(
	surface SurfaceBackend,
	dev *Dev,
	width, height uint32,
	alpha gpu.AlphaMode,
) (SurfaceConfig, error) {
	caps := surface.Capabilities()
	maxDim := dev.MaxTextureDimension2D
	if maxDim < 1 {
		maxDim = 1
	}
	longSide := width
	if height > longSide {
		longSide = height
	}
	if longSide > maxDim {
		fit := func(side uint32) uint32 {
			v := (uint64(side) * uint64(maxDim)) / uint64(longSide)
			if v < 1 {
				return 1
			}
			if v > uint64(maxDim) {
				return maxDim
			}
			return uint32(v)
		}
		width = fit(width)
		height = fit(height)
	}

	// Pick the device format, then bgra8/rgba8, then any non-sRGB, then first supported.
	var chosen wgpu.TextureFormat
	found := false
	preferred := []wgpu.TextureFormat{dev.Format, wgpu.FormatBGRA8Unorm, wgpu.FormatRGBA8Unorm}
	for _, pref := range preferred {
		if pref == "" {
			continue
		}
		for _, f := range caps.Formats {
			if f == pref {
				chosen = f
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		for _, f := range caps.Formats {
			if !f.IsSRGB() {
				chosen = f
				found = true
				break
			}
		}
	}
	if !found && len(caps.Formats) > 0 {
		chosen = caps.Formats[0]
		found = true
	}
	if !found {
		return SurfaceConfig{}, fmt.Errorf("the surface takes no format")
	}

	usage := SurfaceUsageRenderAttachment
	if (caps.Usages & SurfaceUsageCopyDst) != 0 {
		usage |= SurfaceUsageCopyDst
	}
	return SurfaceConfig{
		Usage:                      usage,
		Format:                     chosen,
		Width:                      width,
		Height:                     height,
		AlphaMode:                  selectAlphaMode(caps.AlphaModes, alpha),
		DesiredMaximumFrameLatency: 2,
	}, nil
}

// BlitShaderWGSL is the full-screen triangle shader used when scaling or
// converting formats during surface presentation.
const BlitShaderWGSL = "@group(0) @binding(0) var canvas: texture_2d<f32>;\n" +
	"@group(0) @binding(1) var linear: sampler;\n" +
	"struct Out { @builtin(position) p: vec4f, @location(0) uv: vec2f }\n" +
	"@vertex fn vs(@builtin(vertex_index) i: u32) -> Out {\n" +
	"    let uv = vec2f(f32((i << 1u) & 2u), f32(i & 2u));\n" +
	"    return Out(vec4f(uv * vec2f(2.0, -2.0) + vec2f(-1.0, 1.0), 0.0, 1.0), uv);\n" +
	"}\n" +
	"@fragment fn fs(o: Out) -> @location(0) vec4f { return textureSample(canvas, linear, o.uv); }\n"

// Blit caches per-device-generation resources and per-format render pipelines
// for drawing a canvas texture into a surface texture of another size or format.
type Blit struct {
	hasMade   bool
	gen       uint64
	layout    wgpu.BindGroupLayout
	sampler   wgpu.Sampler
	module    wgpu.ShaderModule
	pipelines map[wgpu.TextureFormat]wgpu.RenderPipeline
}

// Draw encodes a full-screen triangle blit from from into to.
func (b *Blit) Draw(dev *Dev, encoder wgpu.CommandEncoder, from, to wgpu.Texture, format wgpu.TextureFormat) {
	if !b.hasMade || b.gen != dev.Generation {
		b.layout = dev.Device.CreateBindGroupLayout([]wgpu.BindGroupLayoutEntry{
			{Binding: 0, Visibility: wgpu.ShaderStageFragment, Kind: "texture"},
			{Binding: 1, Visibility: wgpu.ShaderStageFragment, Kind: "sampler"},
		})
		b.sampler = dev.Device.CreateSampler(wgpu.SamplerDescriptor{
			MagFilter: "linear",
			MinFilter: "linear",
		})
		b.module = dev.Device.CreateShaderModule(BlitShaderWGSL)
		b.gen = dev.Generation
		b.hasMade = true
		b.pipelines = make(map[wgpu.TextureFormat]wgpu.RenderPipeline)
	}
	pipeline, ok := b.pipelines[format]
	if !ok {
		pl := dev.Device.CreatePipelineLayout([]wgpu.BindGroupLayout{b.layout})
		var desc wgpu.RenderPipelineDescriptor
		desc.Label = "blit"
		desc.Layout = pl
		desc.Vertex.Module = b.module
		desc.Vertex.EntryPoint = "vs"
		desc.Fragment = &wgpu.FragmentState{
			Module:     b.module,
			EntryPoint: "fs",
			Targets:    []*wgpu.ColorTargetState{{Format: format}},
		}
		pipeline = dev.Device.CreateRenderPipeline(desc)
		b.pipelines[format] = pipeline
	}
	srcView := from.CreateView(wgpu.ViewDescriptor{})
	group := dev.Device.CreateBindGroup(b.layout, []wgpu.BindGroupEntry{
		{Binding: 0, View: srcView},
		{Binding: 1, Sampler: b.sampler},
	})
	dstView := to.CreateView(wgpu.ViewDescriptor{})
	pass := encoder.BeginRenderPass(wgpu.RenderPassDescriptor{
		Label: "blit",
		ColorAttachments: []*wgpu.ColorAttachment{
			{
				View: dstView,
				Ops:  wgpu.ColorOperations{Clear: true, ClearValue: wgpu.ColorTransparent, Store: wgpu.StoreOpStore},
			},
		},
	})
	pass.SetPipeline(pipeline)
	pass.SetBindGroup(0, group, nil)
	pass.Draw(0, 3, 0, 1)
	pass.End()
}

// GpuStats tracks presentation counts and timing for diagnostics and tests.
type GpuStats struct {
	PresentedCount uint64
	TotalMicros    float64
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

// PresentFailure records a canvas key and its surface failure reason.
type PresentFailure struct {
	Key    string
	Reason string
}

// Surfaces coordinates asynchronous presentation of a run's canvases into
// attached native surfaces on a dedicated background goroutine.
type Surfaces struct {
	provider DeviceProvider

	mu        sync.Mutex
	cond      *sync.Cond
	slots     map[string]*surfaceSlot
	latest    map[string]Frame
	dirty     map[string]struct{}
	attaching map[string]pendingAttach
	started   bool
	stopped   bool
	done      chan struct{}

	failedMu sync.Mutex
	failed   []PresentFailure

	statsMu sync.Mutex
	stats   GpuStats
}

// NewSurfaces creates a Surfaces coordinator using provider to check active device generations.
func NewSurfaces(provider DeviceProvider) *Surfaces {
	s := &Surfaces{
		provider:  provider,
		slots:     make(map[string]*surfaceSlot),
		latest:    make(map[string]Frame),
		dirty:     make(map[string]struct{}),
		attaching: make(map[string]pendingAttach),
	}
	s.cond = sync.NewCond(&s.mu)
	return s
}

// Attach binds or resizes a native surface for canvas key and ensures the presenter loop is running.
func (s *Surfaces) Attach(key string, surface *GpuSurface, width, height uint32) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	if _, exists := s.slots[key]; exists {
		s.attaching[key] = pendingAttach{surface: surface, width: width, height: height}
	} else {
		att := NewAttached(surface, width, height)
		att.provider = s.provider
		s.slots[key] = &surfaceSlot{attached: att}
	}
	s.dirty[key] = struct{}{}
	if !s.started {
		s.started = true
		s.done = make(chan struct{})
		go s.presentLoop()
	}
	s.mu.Unlock()
	s.cond.Signal()
}

// Detach unbinds key, waiting only for any in-progress present on key to finish.
func (s *Surfaces) Detach(key string) {
	s.mu.Lock()
	delete(s.attaching, key)
	slot := s.slots[key]
	delete(s.slots, key)
	s.mu.Unlock()
	if slot != nil {
		slot.mu.Lock()
		att := slot.attached
		slot.attached = nil
		slot.mu.Unlock()
		if att != nil {
			att.Close()
		}
	}
}

// Frame records the newest rendered Frame for canvas key and wakes the presenter if attached.
func (s *Surfaces) Frame(key string, frame Frame) {
	s.mu.Lock()
	s.latest[key] = frame
	s.dirty[key] = struct{}{}
	_, wake := s.slots[key]
	s.mu.Unlock()
	if wake {
		s.cond.Signal()
	}
}

// Clear forgets cached frames (for example after a device loss).
func (s *Surfaces) Clear() {
	s.mu.Lock()
	clear(s.latest)
	clear(s.dirty)
	s.mu.Unlock()
}

// Failures drains and returns accumulated presentation failures.
func (s *Surfaces) Failures() []PresentFailure {
	s.failedMu.Lock()
	out := s.failed
	s.failed = nil
	s.failedMu.Unlock()
	return out
}

// Stats returns a snapshot of presentation statistics.
func (s *Surfaces) Stats() GpuStats {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	return s.stats
}

// Stop terminates the presenter goroutine and releases all attached surfaces.
func (s *Surfaces) Stop() {
	s.mu.Lock()
	s.stopped = true
	clear(s.latest)
	clear(s.attaching)
	slots := make([]*surfaceSlot, 0, len(s.slots))
	for _, sl := range s.slots {
		slots = append(slots, sl)
	}
	clear(s.slots)
	done := s.done
	s.mu.Unlock()

	s.cond.Broadcast()
	if done != nil {
		<-done
	}
	for _, sl := range slots {
		sl.mu.Lock()
		att := sl.attached
		sl.attached = nil
		sl.mu.Unlock()
		if att != nil {
			att.Close()
		}
	}
}

type presentWork struct {
	key       string
	slot      *surfaceSlot
	frame     Frame
	attaching *pendingAttach
}

func (s *Surfaces) presentLoop() {
	defer close(s.done)
	var blit Blit
	for {
		var work []presentWork
		s.mu.Lock()
		for {
			if s.stopped {
				s.mu.Unlock()
				return
			}
			for key := range s.dirty {
				slot, hasSlot := s.slots[key]
				frame, hasFrame := s.latest[key]
				if !hasSlot || !hasFrame {
					continue
				}
				delete(s.dirty, key)
				var pending *pendingAttach
				if pa, ok := s.attaching[key]; ok {
					delete(s.attaching, key)
					cp := pa
					pending = &cp
				}
				work = append(work, presentWork{key: key, slot: slot, frame: frame, attaching: pending})
			}
			if len(work) > 0 {
				break
			}
			s.cond.Wait()
		}
		s.mu.Unlock()

		for _, item := range work {
			item.slot.mu.Lock()
			if item.attaching != nil {
				if item.slot.attached != nil && item.slot.attached.native == item.attaching.surface {
					item.slot.attached.Resize(item.attaching.width, item.attaching.height)
				} else {
					if item.slot.attached != nil {
						item.slot.attached.Close()
					}
					att := NewAttached(item.attaching.surface, item.attaching.width, item.attaching.height)
					att.provider = s.provider
					item.slot.attached = att
				}
			}
			if s.provider != nil {
				cur := s.provider.Current()
				if cur == nil || cur.Generation != item.frame.Dev.Generation {
					item.slot.mu.Unlock()
					continue
				}
			}
			if item.slot.attached == nil {
				item.slot.mu.Unlock()
				continue
			}

			started := time.Now()
			shown, err := item.slot.attached.Present(&item.frame, &blit)
			if err == nil && shown == ShownYes {
				elapsedUS := float64(time.Since(started).Nanoseconds()) / 1e3
				s.statsMu.Lock()
				s.stats.PresentedCount++
				s.stats.TotalMicros += elapsedUS
				s.statsMu.Unlock()
			}
			switch {
			case err != nil:
				item.slot.attached.Close()
				item.slot.attached = nil
				item.slot.mu.Unlock()
				s.failedMu.Lock()
				s.failed = append(s.failed, PresentFailure{Key: item.key, Reason: err.Error()})
				s.failedMu.Unlock()
			case shown == ShownTimeout:
				item.slot.mu.Unlock()
				s.mu.Lock()
				s.dirty[item.key] = struct{}{}
				s.mu.Unlock()
			default:
				item.slot.mu.Unlock()
			}
		}
	}
}
