package gpu

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Phase is the error reporting phase for program GPU errors.
const Phase = "gpu"

const (
	// MaxTextureDimension2D is the enforced 2D texture dimension cap.
	MaxTextureDimension2D uint32 = 4096
	// MaxBufferSize is the enforced maximum buffer allocation size (64 MiB).
	MaxBufferSize uint64 = 64 * 1024 * 1024
)

// Backend identifies the underlying graphics API.
type Backend uint8

const (
	BackendMetal Backend = iota
	BackendDx12
	BackendVulkan
	BackendGL
	BackendWebGPU
)

// TextureFormat identifies a canvas texture pixel format.
type TextureFormat uint8

const (
	FormatBgra8Unorm TextureFormat = iota
	FormatRgba8Unorm
	FormatOther
)

// String returns the canonical format name.
func (f TextureFormat) String() string {
	switch f {
	case FormatBgra8Unorm:
		return "Bgra8Unorm"
	case FormatRgba8Unorm:
		return "Rgba8Unorm"
	default:
		return "Other"
	}
}

// Limits describes device capabilities validated against DeviceLimits.
type Limits struct {
	MaxTextureDimension2D   uint32
	MaxBufferSize           uint64
	MaxBindGroups           uint32
	MaxBindingsPerBindGroup uint32
	MaxNonSamplerBindings   uint32
}

// TextureDescriptor describes a canvas texture allocation.
type TextureDescriptor struct {
	Label  string
	Width  uint32
	Height uint32
	Format TextureFormat
}

// Texture represents an allocated GPU canvas texture.
type Texture interface {
	Width() uint32
	Height() uint32
	Format() TextureFormat
}

// Device abstracts the host GPU device.
type Device interface {
	Limits() Limits
	Poll() error
	CreateTexture(desc TextureDescriptor) Texture
}

// Queue abstracts the host GPU submission queue.
type Queue interface {
	OnSubmittedWorkDone(cb func())
}

// DeviceLimits returns the minimum WebGPU limits required by a run.
func DeviceLimits() Limits {
	return Limits{
		MaxTextureDimension2D:   MaxTextureDimension2D,
		MaxBufferSize:           MaxBufferSize,
		MaxBindGroups:           4,
		MaxBindingsPerBindGroup: 1000,
		MaxNonSamplerBindings:   1000000,
	}
}

// ClampSize clamps physical canvas dimensions so the longer side does not exceed
// MaxTextureDimension2D while preserving aspect ratio (minimum 1 on each side).
func ClampSize(width, height uint32) (uint32, uint32) {
	// Fast path when both sides already fit within the dimension cap.
	long := max(width, height)
	if long <= MaxTextureDimension2D {
		return width, height
	}
	fit := func(side uint32) uint32 {
		scaled := uint64(side) * uint64(MaxTextureDimension2D) / uint64(long)
		if scaled < 1 {
			return 1
		}
		return uint32(scaled)
	}
	return fit(width), fit(height)
}

// PreferredFormat returns the preferred canvas texture format for backend.
func PreferredFormat(backend Backend) TextureFormat {
	if backend == BackendMetal || backend == BackendDx12 {
		return FormatBgra8Unorm
	}
	return FormatRgba8Unorm
}

// ErrorKind distinguishes program errors from client/driver errors.
type ErrorKind uint8

const (
	ErrorProgram ErrorKind = iota
	ErrorClient
)

// Stops specifies which canvases an error stopped.
type Stops struct {
	All      bool
	Canvases []string
}

// GpuError describes why one or more canvases were stopped.
type GpuError struct {
	Kind     ErrorKind
	Message  string
	Canvases Stops
}

// Error implements the error interface.
func (e *GpuError) Error() string {
	return e.Message
}

// SavedStop stores a snapshot-serializable stop error.
type SavedStop struct {
	Kind    ErrorKind
	Message string
}

// SavedCanvasStop pairs a canvas key with its SavedStop.
type SavedCanvasStop struct {
	Key  string
	Stop SavedStop
}

// SavedStops holds all stopped canvases for snapshot persistence.
type SavedStops struct {
	All      *SavedStop
	Canvases []SavedCanvasStop
}

// AlphaMode selects how the host composites a canvas texture.
type AlphaMode uint8

const (
	AlphaOpaque AlphaMode = iota
	AlphaPremultiplied
)

// Canvas is the host-visible texture snapshot of a rendered GPU canvas.
type Canvas struct {
	Texture Texture
	Alpha   AlphaMode
	Version uint64
}

type target struct {
	key     string
	present bool
	width   uint32
	height  uint32
	format  *TextureFormat
	alpha   AlphaMode
	texture Texture
	fresh   bool
	made    uint64
	version uint64
}

func (t *target) ensureTexture(dev Device) Texture {
	// Skip allocation until configured with non-zero dimensions.
	if t.format == nil || t.width == 0 || t.height == 0 {
		return nil
	}
	if t.texture != nil && t.texture.Width() == t.width && t.texture.Height() == t.height && t.texture.Format() == *t.format {
		return t.texture
	}
	t.texture = dev.CreateTexture(TextureDescriptor{
		Label:  "canvas",
		Width:  t.width,
		Height: t.height,
		Format: *t.format,
	})
	t.made++
	return t.texture
}

type tracked struct {
	submit   *Submit
	keys     []string
	reported bool
}

// Gpu manages a program run's WebGPU resources, canvases, limits, and hang detection.
type Gpu struct {
	device         Device
	queue          Queue
	format         TextureFormat
	canvases       []*target
	stopped        map[string]*GpuError
	all            *GpuError
	submits        []*tracked
	strikes        Strikes
	hung           *GpuError
	lost           bool
	inFlightAtLoss bool
	lastHandle     uint64
	staleUpTo      uint64
	memoryBytes    uint64
	handleSizes    map[uint64]uint64
	contextHandles map[uint64]string
	viewCanvases   map[uint64]string
}

// Poll polls device without blocking, returning false if device panics with
// "Error in Device::poll" (indicating device loss). Any other panic propagates.
func Poll(device Device) (ok bool) {
	// Catch lost-device poll panics while letting unrelated panics unwind.
	defer func() {
		if r := recover(); r != nil {
			msg, isStr := r.(string)
			if isStr && strings.HasPrefix(msg, "Error in Device::poll") {
				ok = false
				return
			}
			panic(r)
		}
	}()
	_ = device.Poll()
	return true
}

func checkDevice(device Device, format TextureFormat) error {
	// Validate canvas texture format and required device limits.
	if format != FormatBgra8Unorm && format != FormatRgba8Unorm {
		return &GpuError{
			Kind:     ErrorClient,
			Message:  fmt.Sprintf("%s is not a canvas format", format.String()),
			Canvases: Stops{All: true},
		}
	}
	req := DeviceLimits()
	got := device.Limits()
	var low []string
	if got.MaxTextureDimension2D < req.MaxTextureDimension2D {
		low = append(low, "max_texture_dimension_2d")
	}
	if got.MaxBufferSize < req.MaxBufferSize {
		low = append(low, "max_buffer_size")
	}
	if got.MaxBindGroups < req.MaxBindGroups {
		low = append(low, "max_bind_groups")
	}
	if got.MaxBindingsPerBindGroup < req.MaxBindingsPerBindGroup {
		low = append(low, "max_bindings_per_bind_group")
	}

	// Note: max_non_sampler_bindings is intentionally ignored for shared devices.
	if len(low) > 0 {
		return &GpuError{
			Kind:     ErrorClient,
			Message:  fmt.Sprintf("the device's limits are under the spec's: %s", strings.Join(low, ", ")),
			Canvases: Stops{All: true},
		}
	}
	return nil
}

// New creates a Gpu run on device and queue with canvas format.
func New(device Device, queue Queue, format TextureFormat) (*Gpu, error) {
	// Verify device capabilities before initializing state.
	if err := checkDevice(device, format); err != nil {
		return nil, err
	}
	return &Gpu{
		device:         device,
		queue:          queue,
		format:         format,
		stopped:        make(map[string]*GpuError),
		handleSizes:    make(map[uint64]uint64),
		contextHandles: make(map[uint64]string),
		viewCanvases:   make(map[uint64]string),
	}, nil
}

// Device returns the active GPU device.
func (g *Gpu) Device() Device { return g.device }

// Queue returns the active GPU queue.
func (g *Gpu) Queue() Queue { return g.queue }

// PreferredFormat returns the program-facing canvas format name.
func (g *Gpu) PreferredFormat() string {
	if g.format == FormatBgra8Unorm {
		return "bgra8unorm"
	}
	return "rgba8unorm"
}

// Error returns the error that stopped canvas key, or the run-wide error if all stopped.
func (g *Gpu) Error(key string) *GpuError {
	if e, ok := g.stopped[key]; ok {
		return e
	}
	return g.all
}

// Memory returns bytes of buffers and textures currently held by the run.
func (g *Gpu) Memory() uint64 {
	return g.memoryBytes
}

// Resize registers or updates a canvas's physical pixel dimensions.
func (g *Gpu) Resize(key string, width, height uint32) {
	// Mark canvas present and record its physical pixel dimensions.
	t := g.target(key)
	t.present = true
	t.width = width
	t.height = height
}

// Remove marks a canvas as no longer present in the view.
func (g *Gpu) Remove(key string) {
	for _, t := range g.canvases {
		if t.key == key {
			t.present = false
			t.width = 0
			t.height = 0
			return
		}
	}
}

// Canvas returns the current rendered texture and metadata for key, if drawn.
func (g *Gpu) Canvas(key string) (Canvas, bool) {
	// Return canvas metadata only once a texture has been allocated.
	for _, t := range g.canvases {
		if t.key == key && t.texture != nil {
			return Canvas{Texture: t.texture, Alpha: t.alpha, Version: t.version}, true
		}
	}
	return Canvas{}, false
}

// Reset recovers from a device loss with a new device and queue while preserving
// canvas sizes and previously stopped canvases.
func (g *Gpu) Reset(device Device, queue Queue) error {
	// Validate replacement device, record loss if not yet recorded, and clear handles.
	if err := checkDevice(device, g.format); err != nil {
		return err
	}
	g.Lost()
	g.lost = false
	g.device = device
	g.queue = queue
	g.staleUpTo = g.lastHandle
	g.memoryBytes = 0

	// Clear tracked resource handles and drop stale canvas textures.
	clear(g.handleSizes)
	clear(g.contextHandles)
	clear(g.viewCanvases)
	for _, t := range g.canvases {
		t.format = nil
		t.texture = nil
	}
	return nil
}

// LastHandle returns the highest resource handle created so far.
func (g *Gpu) LastHandle() uint64 {
	return g.lastHandle
}

// Restored marks handles up to last as stale after restoring from a snapshot.
func (g *Gpu) Restored(last uint64) {
	if last > g.lastHandle {
		g.lastHandle = last
	}
	g.staleUpTo = g.lastHandle
}

// SavedStops exports all stopped canvases in sorted key order for snapshot storage.
func (g *Gpu) SavedStops() SavedStops {
	// Copy stopped canvases sorted by key and include run-wide stop if set.
	var out SavedStops
	if g.all != nil {
		out.All = &SavedStop{Kind: g.all.Kind, Message: g.all.Message}
	}
	for k, e := range g.stopped {
		out.Canvases = append(out.Canvases, SavedCanvasStop{
			Key:  k,
			Stop: SavedStop{Kind: e.Kind, Message: e.Message},
		})
	}
	slices.SortFunc(out.Canvases, func(a, b SavedCanvasStop) int {
		return strings.Compare(a.Key, b.Key)
	})
	return out
}

// RestoreStops restores stopped canvas errors from a snapshot.
func (g *Gpu) RestoreStops(stops SavedStops) {
	// Reinsert per-canvas stops and run-wide stop without re-reporting them.
	for _, item := range stops.Canvases {
		g.stopped[item.Key] = &GpuError{
			Kind:     item.Stop.Kind,
			Message:  item.Stop.Message,
			Canvases: Stops{Canvases: []string{item.Key}},
		}
	}
	if stops.All != nil {
		g.all = &GpuError{
			Kind:     stops.All.Kind,
			Message:  stops.All.Message,
			Canvases: Stops{All: true},
		}
	}
}

// EndFrame resets per-frame state and marks canvases fresh for the next frame.
func (g *Gpu) EndFrame() {
	for _, t := range g.canvases {
		t.fresh = true
	}
}

// Apply validates and replays a batch of WebGPU ops and binary payload.
func (g *Gpu) Apply(ops []Arg, data []byte) error {
	// Ignore batches once every canvas is stopped.
	if g.all != nil {
		return nil
	}
	keys := g.renderedKeys(ops)
	if len(keys) > 0 && allStopped(keys, g.stopped) {
		return nil
	}

	// Replay each op in order, tracking resource memory, stale handles, and submissions.
	submitted := false
	for _, op := range ops {
		opName, ok := op.Get("op")
		if !ok || opName.Kind != ArgStr {
			return g.stop(keys, ErrorProgram, "missing op name")
		}
		if hArg, ok := op.Get("handle"); ok && hArg.Kind == ArgNum {
			h := uint64(hArg.N)
			if h > g.lastHandle {
				g.lastHandle = h
			}
		}
		if refArg, ok := op.Get("ref"); ok && refArg.Kind == ArgNum {
			ref := uint64(refArg.N)
			if ref >= 1 && ref <= g.staleUpTo {
				// Quietly drop stale pre-loss batches.
				return nil
			}
		}
		switch opName.S {
		case "context":
			keyArg, _ := op.Get("key")
			if !g.isPresent(keyArg.S) {
				return g.stop(keys, ErrorProgram, fmt.Sprintf("unknown canvas %q", keyArg.S))
			}
			t := g.target(keyArg.S)
			fmtVal := g.format
			t.format = &fmtVal
			if alphaArg, ok := op.Get("alphaMode"); ok && alphaArg.S == "premultiplied" {
				t.alpha = AlphaPremultiplied
			} else {
				t.alpha = AlphaOpaque
			}
			if hArg, ok := op.Get("handle"); ok {
				g.contextHandles[uint64(hArg.N)] = keyArg.S
			}
		case "createBuffer":
			sizeArg, _ := op.Get("size")
			sz := uint64(sizeArg.N)
			if sz > MaxBufferSize {
				return g.stop(keys, ErrorProgram, "buffer size exceeds maxBufferSize")
			}
			if hArg, ok := op.Get("handle"); ok {
				g.handleSizes[uint64(hArg.N)] = sz
				g.memoryBytes += sz
			}
		case "destroy":
			if hArg, ok := op.Get("handle"); ok {
				h := uint64(hArg.N)
				if sz, exists := g.handleSizes[h]; exists {
					g.memoryBytes -= sz
					delete(g.handleSizes, h)
				}
			}
		case "renderPass":
			keyArg, _ := op.Get("key")
			if t := g.findTarget(keyArg.S); t != nil && t.present && g.stopped[t.key] == nil {
				if t.ensureTexture(g.device) != nil {
					t.fresh = false
					t.version++
					submitted = true
				}
			}
		case "submit":
			submitted = true
		}
	}

	// Track submitted GPU work for hang detection.
	if submitted {
		g.submits = append(g.submits, &tracked{
			submit: newSubmit(g.queue),
			keys:   slices.Clone(keys),
		})
	}
	return nil
}

// Poll checks for device loss or hung GPU submissions without blocking.
func (g *Gpu) Poll() error {
	// Return any hang error queued by a prior device loss.
	if g.hung != nil {
		e := g.hung
		g.hung = nil
		return e
	}
	if len(g.submits) == 0 || g.lost {
		return nil
	}
	if !Poll(g.device) {
		g.Lost()
		if g.hung != nil {
			e := g.hung
			g.hung = nil
			return e
		}
		return nil
	}
	return g.judgeHangs(time.Now(), Hang)
}

// Lost records a device loss at the current wall-clock time.
func (g *Gpu) Lost() {
	g.LostAt(time.Now())
}

// LostAt records a device loss at timestamp now (for deterministic testing).
func (g *Gpu) LostAt(now time.Time) {
	// Deduplicate repeated loss notifications until Reset.
	if g.lost {
		return
	}
	g.lost = true
	inFlight := g.inFlightAtLoss
	g.inFlightAtLoss = false
	for _, t := range g.submits {
		if t.submit.isDone() {
			g.strikes.finished()
		} else {
			inFlight = true
		}
		t.submit.forget()
	}
	g.submits = nil

	// Record a strike if work was in flight; two strikes within StrikeWindow stop all canvases.
	if inFlight && g.strikes.strike(now) && g.all == nil {
		if err := g.stop(nil, ErrorClient, HangMessage); err != nil {
			if ge, ok := err.(*GpuError); ok {
				g.hung = ge
			}
		}
	}
}

// WorkFinished marks that submitted work finished on the current device (test hook).
func (g *Gpu) WorkFinished() {
	g.strikes.finished()
}

// WorkInFlight marks that the next device loss should observe work in flight (test hook).
func (g *Gpu) WorkInFlight() {
	g.inFlightAtLoss = true
}

// ShapeError stops canvases affected by a malformed batch without replaying it.
func (g *Gpu) ShapeError(ops []Arg, message string) error {
	if g.all != nil {
		return nil
	}
	var keys []string
	if ops != nil {
		keys = g.renderedKeys(ops)
	}
	return g.stop(keys, ErrorProgram, message)
}

func (g *Gpu) judgeHangs(now time.Time, after time.Duration) error {
	// Evaluate all tracked submissions and collect newly hung canvas keys.
	var keys []string
	found := false
	none := false
	kept := g.submits[:0]
	completed := false
	for _, t := range g.submits {
		t.submit.judge(now, after)
		if t.submit.isHung() && !t.reported {
			t.reported = true
			found = true
			if len(t.keys) == 0 {
				none = true
			}
			keys = append(keys, t.keys...)
		}
		if t.submit.isDone() {
			completed = true
		} else {
			kept = append(kept, t)
		}
	}
	g.submits = kept
	if completed {
		g.strikes.finished()
	}
	if !found || g.all != nil {
		return nil
	}
	if none {
		keys = nil
	} else {
		slices.Sort(keys)
		keys = slices.Compact(keys)
	}
	return g.stop(keys, ErrorClient, HangMessage)
}

func (g *Gpu) stop(keys []string, kind ErrorKind, message string) error {
	// Stop only newly affected canvases when keys are specified.
	if len(keys) > 0 {
		var fresh []string
		for _, k := range keys {
			if g.stopped[k] == nil {
				fresh = append(fresh, k)
			}
		}
		if len(fresh) == 0 {
			return nil
		}
		e := &GpuError{
			Kind:     kind,
			Message:  message,
			Canvases: Stops{Canvases: fresh},
		}
		for _, k := range fresh {
			g.stopped[k] = e
		}
		return e
	}

	// Stop all canvases when no specific canvas targets were identified.
	e := &GpuError{
		Kind:     kind,
		Message:  message,
		Canvases: Stops{All: true},
	}
	g.all = e
	freshPresent := false
	for _, t := range g.canvases {
		if t.present && g.stopped[t.key] == nil {
			freshPresent = true
			break
		}
	}
	if freshPresent || len(g.stopped) == 0 {
		return e
	}
	return nil
}

func (g *Gpu) renderedKeys(ops []Arg) []string {
	// Collect unique canvas keys targeted by renderPass ops in this batch.
	var keys []string
	for _, op := range ops {
		opName, ok := op.Get("op")
		if !ok || opName.S != "renderPass" {
			continue
		}
		if k, ok := op.Get("key"); ok && k.Kind == ArgStr && k.S != "" {
			keys = append(keys, k.S)
		}
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

func allStopped(keys []string, stopped map[string]*GpuError) bool {
	for _, k := range keys {
		if stopped[k] == nil {
			return false
		}
	}
	return true
}

func (g *Gpu) isPresent(key string) bool {
	t := g.findTarget(key)
	return t != nil && t.present
}

func (g *Gpu) findTarget(key string) *target {
	for _, t := range g.canvases {
		if t.key == key {
			return t
		}
	}
	return nil
}

func (g *Gpu) target(key string) *target {
	// Return existing target or append a new one.
	if t := g.findTarget(key); t != nil {
		return t
	}
	t := &target{key: key, alpha: AlphaOpaque, fresh: true}
	g.canvases = append(g.canvases, t)
	return t
}
