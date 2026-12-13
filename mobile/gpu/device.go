package gpu

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Backend identifies the underlying graphics API.
type Backend string

const (
	BackendMetal  Backend = "Metal"
	BackendVulkan Backend = "Vulkan"
)

// Limits holds the WebGPU device limits required by the canvas specification.
type Limits struct {
	MaxTextureDimension1D               uint32
	MaxTextureDimension2D               uint32
	MaxTextureDimension3D               uint32
	MaxTextureArrayLayers               uint32
	MaxBindGroups                       uint32
	MaxBindingsPerBindGroup             uint32
	MaxDynamicUniformBuffersPerPipeline uint32
	MaxDynamicStorageBuffersPerPipeline uint32
	MaxSampledTexturesPerShaderStage    uint32
	MaxSamplersPerShaderStage           uint32
	MaxStorageBuffersPerShaderStage     uint32
	MaxStorageTexturesPerShaderStage    uint32
	MaxUniformBuffersPerShaderStage     uint32
	MaxUniformBufferBindingSize         uint32
	MaxStorageBufferBindingSize         uint32
	MinUniformBufferOffsetAlignment     uint32
	MinStorageBufferOffsetAlignment     uint32
	MaxVertexBuffers                    uint32
	MaxBufferSize                       uint64
	MaxVertexAttributes                 uint32
	MaxVertexBufferArrayStride          uint32
	MaxInterStageShaderVariables        uint32
	MaxColorAttachments                 uint32
	MaxColorAttachmentBytesPerSample    uint32
	MaxComputeWorkgroupStorageSize      uint32
	MaxComputeInvocationsPerWorkgroup   uint32
	MaxComputeWorkgroupSizeX            uint32
	MaxComputeWorkgroupSizeY            uint32
	MaxComputeWorkgroupSizeZ            uint32
	MaxComputeWorkgroupsPerDimension    uint32
}

// DeviceLimits returns the minimum WebGPU limits required for GPU canvases.
func DeviceLimits() Limits {
	return Limits{
		MaxTextureDimension1D:               4096,
		MaxTextureDimension2D:               4096,
		MaxTextureDimension3D:               2048,
		MaxTextureArrayLayers:               256,
		MaxBindGroups:                       4,
		MaxBindingsPerBindGroup:             1000,
		MaxDynamicUniformBuffersPerPipeline: 8,
		MaxDynamicStorageBuffersPerPipeline: 4,
		MaxSampledTexturesPerShaderStage:    16,
		MaxSamplersPerShaderStage:           16,
		MaxStorageBuffersPerShaderStage:     8,
		MaxStorageTexturesPerShaderStage:    4,
		MaxUniformBuffersPerShaderStage:     12,
		MaxUniformBufferBindingSize:         65536,
		MaxStorageBufferBindingSize:         128 * 1024 * 1024,
		MinUniformBufferOffsetAlignment:     256,
		MinStorageBufferOffsetAlignment:     256,
		MaxVertexBuffers:                    8,
		MaxBufferSize:                       256 * 1024 * 1024,
		MaxVertexAttributes:                 16,
		MaxVertexBufferArrayStride:          2048,
		MaxInterStageShaderVariables:        16,
		MaxColorAttachments:                 8,
		MaxColorAttachmentBytesPerSample:    32,
		MaxComputeWorkgroupStorageSize:      16384,
		MaxComputeInvocationsPerWorkgroup:   256,
		MaxComputeWorkgroupSizeX:            256,
		MaxComputeWorkgroupSizeY:            256,
		MaxComputeWorkgroupSizeZ:            64,
		MaxComputeWorkgroupsPerDimension:    65535,
	}
}

// AdapterInfo describes a graphics adapter for diagnostic messages.
type AdapterInfo struct {
	Name       string
	Backend    Backend
	Driver     string
	DriverInfo string
}

// Describe formats adapter name, backend, and driver info for error messages.
func Describe(info AdapterInfo) string {
	// Join non-empty driver fields cleanly.
	var parts []string
	if s := strings.TrimSpace(info.Driver); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(info.DriverInfo); s != "" {
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return fmt.Sprintf("%s, %s", info.Name, info.Backend)
	}
	return fmt.Sprintf("%s, %s, driver %s", info.Name, info.Backend, strings.Join(parts, " "))
}

// WebGPUName converts a snake_case limit name such as max_texture_dimension_2d
// into WebGPU camelCase (maxTextureDimension2D).
func WebGPUName(name string) string {
	// Capitalize each segment after the first, uppercasing segments starting with a digit.
	parts := strings.Split(name, "_")
	var b strings.Builder
	for i, part := range parts {
		if part == "" {
			continue
		}
		if i == 0 {
			b.WriteByte(part[0])
		} else {
			b.WriteString(strings.ToUpper(part[:1]))
		}
		rest := part[1:]
		if part[0] >= '0' && part[0] <= '9' {
			b.WriteString(strings.ToUpper(rest))
		} else {
			b.WriteString(rest)
		}
	}
	return b.String()
}

// Under checks whether has satisfies all required limits, returning a comma-separated
// diagnostic string of any limits that fall short, or "" if all limits are met.
func Under(required, has Limits) string {
	// Check each upper-bound and lower-bound limit in canonical order.
	var low []string
	checkMax := func(name string, want, got uint64) {
		if got < want {
			low = append(low, fmt.Sprintf("%s %d (needs %d)", WebGPUName(name), got, want))
		}
	}
	checkMin := func(name string, want, got uint64) {
		if got > want {
			low = append(low, fmt.Sprintf("%s %d (needs %d or less)", WebGPUName(name), got, want))
		}
	}

	entries := []struct {
		name      string
		want, got uint64
		isMin     bool
	}{
		{"max_texture_dimension_1d", uint64(required.MaxTextureDimension1D), uint64(has.MaxTextureDimension1D), false},
		{"max_texture_dimension_2d", uint64(required.MaxTextureDimension2D), uint64(has.MaxTextureDimension2D), false},
		{"max_texture_dimension_3d", uint64(required.MaxTextureDimension3D), uint64(has.MaxTextureDimension3D), false},
		{"max_texture_array_layers", uint64(required.MaxTextureArrayLayers), uint64(has.MaxTextureArrayLayers), false},
		{"max_bind_groups", uint64(required.MaxBindGroups), uint64(has.MaxBindGroups), false},
		{"max_bindings_per_bind_group", uint64(required.MaxBindingsPerBindGroup), uint64(has.MaxBindingsPerBindGroup), false},
		{"max_dynamic_uniform_buffers_per_pipeline_layout", uint64(required.MaxDynamicUniformBuffersPerPipeline), uint64(has.MaxDynamicUniformBuffersPerPipeline), false},
		{"max_dynamic_storage_buffers_per_pipeline_layout", uint64(required.MaxDynamicStorageBuffersPerPipeline), uint64(has.MaxDynamicStorageBuffersPerPipeline), false},
		{"max_sampled_textures_per_shader_stage", uint64(required.MaxSampledTexturesPerShaderStage), uint64(has.MaxSampledTexturesPerShaderStage), false},
		{"max_samplers_per_shader_stage", uint64(required.MaxSamplersPerShaderStage), uint64(has.MaxSamplersPerShaderStage), false},
		{"max_storage_buffers_per_shader_stage", uint64(required.MaxStorageBuffersPerShaderStage), uint64(has.MaxStorageBuffersPerShaderStage), false},
		{"max_storage_textures_per_shader_stage", uint64(required.MaxStorageTexturesPerShaderStage), uint64(has.MaxStorageTexturesPerShaderStage), false},
		{"max_uniform_buffers_per_shader_stage", uint64(required.MaxUniformBuffersPerShaderStage), uint64(has.MaxUniformBuffersPerShaderStage), false},
		{"max_uniform_buffer_binding_size", uint64(required.MaxUniformBufferBindingSize), uint64(has.MaxUniformBufferBindingSize), false},
		{"max_storage_buffer_binding_size", uint64(required.MaxStorageBufferBindingSize), uint64(has.MaxStorageBufferBindingSize), false},
		{"min_uniform_buffer_offset_alignment", uint64(required.MinUniformBufferOffsetAlignment), uint64(has.MinUniformBufferOffsetAlignment), true},
		{"min_storage_buffer_offset_alignment", uint64(required.MinStorageBufferOffsetAlignment), uint64(has.MinStorageBufferOffsetAlignment), true},
		{"max_vertex_buffers", uint64(required.MaxVertexBuffers), uint64(has.MaxVertexBuffers), false},
		{"max_buffer_size", required.MaxBufferSize, has.MaxBufferSize, false},
		{"max_vertex_attributes", uint64(required.MaxVertexAttributes), uint64(has.MaxVertexAttributes), false},
		{"max_vertex_buffer_array_stride", uint64(required.MaxVertexBufferArrayStride), uint64(has.MaxVertexBufferArrayStride), false},
		{"max_inter_stage_shader_variables", uint64(required.MaxInterStageShaderVariables), uint64(has.MaxInterStageShaderVariables), false},
		{"max_color_attachments", uint64(required.MaxColorAttachments), uint64(has.MaxColorAttachments), false},
		{"max_color_attachment_bytes_per_sample", uint64(required.MaxColorAttachmentBytesPerSample), uint64(has.MaxColorAttachmentBytesPerSample), false},
		{"max_compute_workgroup_storage_size", uint64(required.MaxComputeWorkgroupStorageSize), uint64(has.MaxComputeWorkgroupStorageSize), false},
		{"max_compute_invocations_per_workgroup", uint64(required.MaxComputeInvocationsPerWorkgroup), uint64(has.MaxComputeInvocationsPerWorkgroup), false},
		{"max_compute_workgroup_size_x", uint64(required.MaxComputeWorkgroupSizeX), uint64(has.MaxComputeWorkgroupSizeX), false},
		{"max_compute_workgroup_size_y", uint64(required.MaxComputeWorkgroupSizeY), uint64(has.MaxComputeWorkgroupSizeY), false},
		{"max_compute_workgroup_size_z", uint64(required.MaxComputeWorkgroupSizeZ), uint64(has.MaxComputeWorkgroupSizeZ), false},
		{"max_compute_workgroups_per_dimension", uint64(required.MaxComputeWorkgroupsPerDimension), uint64(has.MaxComputeWorkgroupsPerDimension), false},
	}
	for _, e := range entries {
		if e.isMin {
			checkMin(e.name, e.want, e.got)
		} else {
			checkMax(e.name, e.want, e.got)
		}
	}

	return strings.Join(low, ", ")
}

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

type devState uint8

const (
	stateIdle devState = iota
	stateMaking
	stateReady
	stateUnavailable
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

// Manager coordinates asynchronous creation, sharing, loss recovery, and submission serialization
// for the process's GPU device.
type Manager struct {
	mu          sync.Mutex
	cond        *sync.Cond
	state       devState
	dev         *Dev
	unavailable string
	generation  uint64
	listeners   []LossListener
	submitsMu   sync.Mutex
	factory     func(generation uint64) (*Dev, error)
}

// NewManager creates a Manager with an optional custom device factory.
func NewManager(factory func(generation uint64) (*Dev, error)) *Manager {
	m := &Manager{factory: factory}
	m.cond = sync.NewCond(&m.mu)
	return m
}

var defaultManager = NewManager(nil)

// Format returns the preferred canvas texture format for the current platform.
func Format() (string, error) {
	switch runtime.GOOS {
	case "darwin", "ios":
		return "bgra8unorm", nil
	case "linux", "android":
		return "rgba8unorm", nil
	default:
		return "", errors.New("no GPU backend on this platform")
	}
}

func defaultFactory(generation uint64) (*Dev, error) {
	// Construct a platform-appropriate device descriptor with spec limits.
	start := time.Now()
	fmtName, err := Format()
	if err != nil {
		return nil, err
	}
	backend := BackendVulkan
	if fmtName == "bgra8unorm" {
		backend = BackendMetal
	}
	return &Dev{
		Adapter:    "default",
		Backend:    backend,
		Format:     fmtName,
		Generation: generation,
		Limits:     DeviceLimits(),
		MadeMs:     float64(time.Since(start).Microseconds()) / 1000.0,
	}, nil
}

// Prepare starts making the device asynchronously if it is idle.
func (m *Manager) Prepare() {
	// Transition from Idle to Making and spawn device creation.
	m.mu.Lock()
	if m.state != stateIdle {
		m.mu.Unlock()
		return
	}
	m.state = stateMaking
	m.mu.Unlock()
	go m.makeAndPublish()
}

func (m *Manager) makeAndPublish() {
	// Allocate the next generation, invoke the factory, and broadcast readiness.
	m.mu.Lock()
	m.generation++
	gen := m.generation
	factory := m.factory
	m.mu.Unlock()

	if factory == nil {
		factory = defaultFactory
	}
	dev, err := factory(gen)
	if failErr := failDevice(); failErr != nil {
		dev, err = nil, failErr
	}

	// Publish the outcome and wake every waiter and listener.
	m.mu.Lock()
	if err != nil {
		m.state = stateUnavailable
		m.dev = nil
		m.unavailable = err.Error()
	} else {
		m.state = stateReady
		dev.manager = m
		m.dev = dev
		m.unavailable = ""
	}
	listeners := append([]LossListener(nil), m.listeners...)
	m.cond.Broadcast()
	m.mu.Unlock()

	for _, l := range listeners {
		l.Replaced()
	}
}

// Ready returns the device or error if finished, and ready=false if idle or still making.
func (m *Manager) Ready() (*Dev, error, bool) {
	// Inspect current state without blocking.
	m.mu.Lock()
	defer m.mu.Unlock()
	switch m.state {
	case stateReady:
		return m.dev, nil, true
	case stateUnavailable:
		return nil, errors.New(m.unavailable), true
	default:
		return nil, nil, false
	}
}

// Get returns the shared device, creating it and waiting if necessary.
func (m *Manager) Get() (*Dev, error) {
	// Ensure creation has started and wait until Ready or Unavailable.
	m.Prepare()
	m.mu.Lock()
	defer m.mu.Unlock()
	for m.state == stateIdle || m.state == stateMaking {
		m.cond.Wait()
	}
	if m.state == stateReady {
		return m.dev, nil
	}
	return nil, errors.New(m.unavailable)
}

// Current returns the ready device without waiting, or nil if none is ready.
func (m *Manager) Current() *Dev {
	// Return the active device only when in the ready state.
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == stateReady {
		return m.dev
	}
	return nil
}

// Subscribe registers a listener for device loss and replacement events.
func (m *Manager) Subscribe(listener LossListener) {
	m.mu.Lock()
	m.listeners = append(m.listeners, listener)
	m.mu.Unlock()
}

// NotifyLost marks the given generation as lost, notifies listeners, and spawns a replacement.
func (m *Manager) NotifyLost(generation uint64, reason, message string) {
	// Only replace if the lost generation is still the active device.
	m.mu.Lock()
	if m.state != stateReady || m.dev == nil || m.dev.Generation != generation {
		m.mu.Unlock()
		return
	}
	m.dev.lost.Store(true)
	m.dev = nil
	m.state = stateMaking
	listeners := append([]LossListener(nil), m.listeners...)
	m.mu.Unlock()

	for _, l := range listeners {
		l.Lost(reason, message)
	}
	go m.makeAndPublish()
}

// Submits locks the shared queue-submission mutex and returns an unlock callback.
func (m *Manager) Submits() func() {
	m.submitsMu.Lock()
	return m.submitsMu.Unlock
}

// WatchSubmits creates a Watch for work submitted on dev while the submission lock is held.
func WatchSubmits(dev *Dev) *Watch {
	w := &Watch{started: time.Now()}
	if dev == nil || dev.IsLost() {
		w.Complete()
	}
	return w
}

// Package-level helpers delegating to the default process-wide Manager.

// Prepare starts making the default shared GPU device asynchronously.
func Prepare() { defaultManager.Prepare() }

// Ready returns the default shared GPU device if ready.
func Ready() (*Dev, error, bool) { return defaultManager.Ready() }

// Get returns the default shared GPU device, waiting for creation if needed.
func Get() (*Dev, error) { return defaultManager.Get() }

// Current returns the default shared GPU device if ready, without waiting.
func Current() *Dev { return defaultManager.Current() }

// Submits locks the default shared submission mutex and returns its unlock function.
func Submits() func() { return defaultManager.Submits() }
