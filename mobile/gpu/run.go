package gpu

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aperturerobotics/isojs/core"
	basegpu "github.com/aperturerobotics/isojs/gpu"
)

type heldKind int

const (
	heldBatch heldKind = iota
	heldShape
	heldEndFrame
	heldCanvases
	heldResize
)

type heldOp struct {
	kind    heldKind
	ops     []Arg
	hasOps  bool
	bytes   []byte
	message string
	at      *core.Location
	keys    []string
	key     string
	width   uint32
	height  uint32
}

// canvasVersion is a canvas's last seen version and, when told is set, the opaque state last
// told to the host as live. A canvas added to the list starts as an untold baseline, so its
// pre-removal texture is neither presented again nor announced until the program draws to it.
type canvasVersion struct {
	version uint64
	opaque  bool
	told    bool
}

type canvasSize struct {
	width  uint32
	height uint32
}

type restoredSnapshot struct {
	last  uint64
	stops SavedStops
}

type lossEvent struct {
	reason  string
	message string
}

// errNoEngine is the failure of a device that cannot replay GPU batches.
var errNoEngine = errors.New("the GPU device has no replay engine")

type runState struct {
	gpu      GpuEngine
	dev      *Dev
	keys     []string
	sizes    map[string]canvasSize
	versions map[string]canvasVersion
	held     *[]heldOp
	waiting  bool
	restore  *restoredSnapshot
	flights  []*Watch
}

// LiveGpu coordinates a live run's GPU engine, surfaces, device-loss recovery,
// and frame pacing on behalf of the host run.
type LiveGpu struct {
	ctx      LiveContext
	devices  DeviceManager
	surfaces *SurfaceManager

	stateMu sync.Mutex
	state   runState

	sentMu sync.Mutex
	sent   map[string]canvasSize

	lossMu sync.Mutex
	loss   *lossEvent

	replaced atomic.Bool

	hangsMu sync.Mutex
	hangs   []*GpuError
}

// New creates a LiveGpu for ctx, prepares the shared GPU device, and subscribes to device-loss notifications.
func New(ctx LiveContext, devices DeviceManager) *LiveGpu {
	// Start asynchronous device preparation before constructing the run state.
	devices.Prepare()
	run := &LiveGpu{
		ctx:      ctx,
		devices:  devices,
		surfaces: NewSurfaceManager(),
		state: runState{
			sizes:    make(map[string]canvasSize),
			versions: make(map[string]canvasVersion),
		},
		sent: make(map[string]canvasSize),
	}
	devices.Subscribe(run)
	return run
}

// Surfaces returns the underlying SurfaceManager.
func (g *LiveGpu) Surfaces() *SurfaceManager {
	return g.surfaces
}

func (g *LiveGpu) tell(key *string, state GpuCanvasState) {
	if g.ctx != nil {
		g.ctx.OnGpuCanvas(key, state)
	}
}

func (g *LiveGpu) stopped(e *GpuError, at *core.Location) {
	// Build a stopped state helper that only marks the first program error for reporting.
	makeState := func(report bool) GpuCanvasState {
		var line, col *uint32
		if at != nil {
			l, c := at.Line, at.Column
			line, col = &l, &c
		}
		return StoppedCanvasState(e.Kind, e.Message, report && e.Kind == GpuErrorProgram, line, col)
	}

	if e.Canvases.All {
		g.tell(nil, makeState(true))
		return
	}
	for i, k := range e.Canvases.Canvases {
		key := k
		g.tell(&key, makeState(i == 0))
	}
}

func buildEngine(dev *Dev) (GpuEngine, error) {
	if dev.Engine == nil {
		return nil, errNoEngine
	}
	return dev.Engine(dev.Format)
}

func (g *LiveGpu) start(st *runState) error {
	// Acquire the shared device and construct a per-run GPU engine on it.
	dev, err := g.devices.Get()
	if err != nil {
		return err
	}
	engine, err := buildEngine(dev)
	if err != nil {
		return err
	}
	st.gpu = engine
	st.dev = dev
	return nil
}

// Input returns { available, format } for the guest program at startup.
// While the device is still initializing, posted GPU batches are queued until it is ready.
func (g *LiveGpu) Input() core.HostValue {
	// Start the engine now if the device is ready, wait for the device if it is
	// still being made, or note why there is no GPU.
	g.stateMu.Lock()
	var unavailable string
	if g.state.gpu == nil && !g.state.waiting {
		_, errMsg, isReady := g.devices.Ready()
		switch {
		case isReady && errMsg == "":
			if err := g.start(&g.state); err != nil {
				unavailable = err.Error()
			}
		case isReady && errMsg != "":
			unavailable = errMsg
		default:
			if _, err := g.devices.Format(); err == nil {
				g.state.waiting = true
				empty := []heldOp{}
				g.state.held = &empty
			} else {
				unavailable = err.Error()
			}
		}
	}

	// Determine availability and preferred texture format before releasing the lock.
	available := g.state.gpu != nil || g.state.waiting
	format := DefaultCanvasFormat
	if g.state.gpu != nil {
		format = g.state.gpu.PreferredFormat()
	} else if f, err := g.devices.Format(); err == nil && f != "" {
		format = f
	}
	if f, ok := inputFormatOverride(); ok {
		format = f
	}
	g.stateMu.Unlock()

	// Tell the host why there is no GPU, then return whether one is available and
	// its format.
	if unavailable != "" {
		g.tell(nil, UnavailableCanvasState(unavailable))
	}
	return core.ObjectValue(
		core.ObjectField{Key: "available", Value: core.BoolValue(available)},
		core.ObjectField{Key: "format", Value: core.StringValue(format)},
	)
}

// Saved returns the highest handle created and the canvases stopped by errors, for snapshotting.
func (g *LiveGpu) Saved() (uint64, SavedStops) {
	// Read either from the live engine or from an unapplied snapshot restore.
	g.stateMu.Lock()
	defer g.stateMu.Unlock()
	if g.state.gpu != nil {
		return g.state.gpu.LastHandle(), g.state.gpu.SavedStops()
	}
	if g.state.restore != nil {
		return g.state.restore.last, g.state.restore.stops.Clone()
	}
	return 0, SavedStops{}
}

// Restored initializes GPU state for a run resumed from a snapshot.
// The guest is notified of a device loss so it recreates resources, while previously stopped canvases remain stopped.
func (g *LiveGpu) Restored(last uint64, keys []string, stops SavedStops) {
	// Record the canvases and keep the snapshot to restore.
	g.stateMu.Lock()
	for _, k := range keys {
		if _, ok := g.state.sizes[k]; !ok {
			g.state.sizes[k] = canvasSize{}
		}
	}
	g.state.keys = append([]string(nil), keys...)
	g.state.restore = &restoredSnapshot{last: last, stops: stops.Clone()}

	// Start the engine immediately if the device is ready, or hold work until it becomes ready.
	var unavailable string
	_, errMsg, isReady := g.devices.Ready()
	switch {
	case isReady && errMsg == "":
		if err := g.start(&g.state); err != nil {
			unavailable = err.Error()
		}
	case isReady && errMsg != "":
		unavailable = errMsg
	default:
		g.state.waiting = true
		empty := []heldOp{}
		g.state.held = &empty
	}

	// Restore the snapshot into the engine if one started, keeping the stops to
	// tell.
	var told []restoredStopNotice
	if g.state.gpu != nil {
		told = g.restoreIn(&g.state)
	}
	g.stateMu.Unlock()

	// Deliver the synthetic device-loss message before reporting canvas states.
	if g.ctx != nil {
		g.ctx.Deliver(lostMessage("unknown", ""))
	}
	if unavailable != "" {
		g.tell(nil, UnavailableCanvasState(unavailable))
		return
	}
	g.tellRestored(told)
}

type restoredStopNotice struct {
	key  *string
	stop SavedStop
}

func (g *LiveGpu) restoreIn(st *runState) []restoredStopNotice {
	// Take the snapshot to restore, if an engine and a snapshot are both present.
	if st.gpu == nil || st.restore == nil {
		return nil
	}
	snap := st.restore
	st.restore = nil

	// Apply saved handle floor and stops to the fresh GPU engine.
	st.gpu.Restored(snap.last)
	var told []restoredStopNotice
	if snap.stops.All != nil {
		told = append(told, restoredStopNotice{key: nil, stop: *snap.stops.All})
	}
	for _, k := range slices.Sorted(maps.Keys(snap.stops.Canvases)) {
		key := k
		told = append(told, restoredStopNotice{key: &key, stop: snap.stops.Canvases[k]})
	}
	st.gpu.RestoreStops(snap.stops)
	for _, k := range st.keys {
		sz := st.sizes[k]
		st.gpu.Resize(k, sz.width, sz.height)
	}
	return told
}

func (g *LiveGpu) tellRestored(told []restoredStopNotice) {
	for _, item := range told {
		g.tell(item.key, StoppedCanvasState(item.stop.Kind, item.stop.Message, false, nil, nil))
	}
}

// Due processes pending asynchronous GPU events on the run's thread:
// device losses, hang detections, device replacements, and surface failures.
func (g *LiveGpu) Due() {
	// Handle pending device loss first so held operations start accumulating immediately.
	g.processLoss()

	// Report any GPU hangs detected by background polling.
	g.hangsMu.Lock()
	hangs := g.hangs
	g.hangs = nil
	g.hangsMu.Unlock()
	for _, e := range hangs {
		g.stopped(e, nil)
	}

	// Replay held work if a replacement device has become ready.
	if g.replaced.Swap(false) {
		g.replace()
	}

	// Report any surface presentation failures as non-reported client stops.
	for _, failure := range g.surfaces.DrainFailures() {
		key := failure.key
		g.tell(&key, StoppedCanvasState(GpuErrorClient, failure.why, false, nil, nil))
	}
}

func (g *LiveGpu) processLoss() {
	// Take the pending loss, if any.
	g.lossMu.Lock()
	ev := g.loss
	g.loss = nil
	g.lossMu.Unlock()
	if ev == nil {
		return
	}

	// Mark the engine lost, check for second-strike hang errors, and transition to holding ops.
	g.stateMu.Lock()
	var hung *GpuError
	if g.state.gpu != nil {
		g.state.gpu.Lost()
		hung = g.state.gpu.Poll()
	}
	if g.state.gpu == nil {
		g.stateMu.Unlock()
		return
	}

	// Collect the canvases that no error had already stopped.
	var lostKeys []string
	for _, k := range g.state.keys {
		if g.state.gpu.Error(k) == nil {
			lostKeys = append(lostKeys, k)
		}
	}

	// Hold operations until a replacement device is ready, and forget the lost
	// device's versions and flights.
	if g.state.held == nil {
		empty := []heldOp{}
		g.state.held = &empty
	}
	clear(g.state.versions)
	g.state.flights = nil
	g.stateMu.Unlock()

	// Clear presented surfaces, notify the guest program, then notify the host of each lost canvas.
	g.surfaces.Clear()
	if g.ctx != nil {
		g.ctx.Deliver(lostMessage(ev.reason, ev.message))
	}
	if hung != nil {
		g.stopped(hung, nil)
	}
	why := fmt.Sprintf("the GPU device was lost (%s)", ev.reason)
	if ev.message != "" {
		why = fmt.Sprintf("the GPU device was lost (%s): %s", ev.reason, ev.message)
	}
	for _, k := range lostKeys {
		key := k
		g.tell(&key, LostCanvasState(why))
	}
}

func (g *LiveGpu) replace() {
	// Do nothing unless operations are held for a device.
	g.stateMu.Lock()
	if g.state.held == nil {
		g.stateMu.Unlock()
		return
	}

	// Take the held operations and note whether this is the first device the run waited for.
	first := g.state.waiting
	g.state.waiting = false
	held := *g.state.held
	g.state.held = nil

	// Start or reset the engine on the current device, telling the host when that
	// fails.
	dev, startErr := g.startOrReset(&g.state)
	if startErr != nil {
		g.state.gpu = nil
		// Only the first device's failure consumes a pending restore; it was told of a loss already.
		hadRestore := false
		if first {
			hadRestore = g.state.restore != nil
			g.state.restore = nil
		}
		g.stateMu.Unlock()

		if first && !hadRestore && g.ctx != nil {
			g.ctx.Deliver(lostMessage("unknown", startErr.Message))
		}
		g.tell(nil, UnavailableCanvasState(startErr.Message))
		return
	}
	g.state.dev = dev
	told := g.restoreIn(&g.state)
	g.stateMu.Unlock()

	// Report restored stops before replaying queued commands in order.
	g.tellRestored(told)
	g.stateMu.Lock()
	defer g.stateMu.Unlock()
	for _, h := range held {
		switch h.kind {
		case heldBatch:
			g.batchIn(&g.state, h.ops, h.bytes, h.at)
		case heldShape:
			var ops []Arg
			if h.hasOps {
				ops = h.ops
			}
			g.shapeIn(&g.state, ops, h.hasOps, h.message, h.at)
		case heldEndFrame:
			if g.state.gpu != nil {
				g.state.gpu.EndFrame()
				g.frameEndLoss(&g.state)
			}
		case heldCanvases:
			canvasesIn(&g.state, g.surfaces, h.keys)
		case heldResize:
			resizeIn(&g.state, h.key, h.width, h.height)
		}
	}
}

func (g *LiveGpu) startOrReset(st *runState) (*Dev, *GpuError) {
	// Take the current device, then reset the existing engine on it or build one.
	dev := g.devices.Current()
	if dev == nil {
		_, errMsg, isReady := g.devices.Ready()
		msg := "no GPU device could be made"
		if isReady && errMsg != "" {
			msg = errMsg
		}
		return nil, &GpuError{Kind: GpuErrorClient, Message: msg, Canvases: Stops{All: true}}
	}
	if st.gpu != nil {
		if err := st.gpu.Reset(dev); err != nil {
			return nil, err
		}
		return dev, nil
	}
	engine, err := buildEngine(dev)
	if err != nil {
		return nil, &GpuError{Kind: GpuErrorClient, Message: err.Error(), Canvases: Stops{All: true}}
	}
	st.gpu = engine
	return dev, nil
}

func (g *LiveGpu) shapeIn(st *runState, ops []Arg, hasOps bool, message string, at *core.Location) {
	if st.gpu == nil {
		return
	}
	var argSlice []Arg
	if hasOps {
		argSlice = ops
	}
	if err := st.gpu.ShapeError(argSlice, message); err != nil {
		g.stopped(err, at)
	}
}

func (g *LiveGpu) batchIn(st *runState, ops []Arg, data []byte, at *core.Location) {
	// Do nothing without an engine.
	if st.gpu == nil {
		return
	}

	// Replay the batch and record submission timing.
	started := time.Now()
	appliedErr := st.gpu.Apply(ops, data)
	var watch *Watch
	if st.dev != nil {
		watch = g.devices.WatchSubmit(st.dev)
	}
	g.surfaces.RecordReplay(float64(time.Since(started).Microseconds()))

	// If apply failed, poll once to see whether a device loss explains the error.
	if appliedErr != nil {
		if st.dev != nil {
			g.devices.Poll(st.dev, false)
		}
		g.lossMu.Lock()
		hasLoss := g.loss != nil
		g.lossMu.Unlock()
		if hasLoss {
			return
		}
		g.stopped(appliedErr, at)
	}
	if watch != nil {
		st.flights = append(st.flights, watch)
	}
	g.present(st)
}

func (g *LiveGpu) inFlight(st *runState) (*Dev, *Watch) {
	if st.dev == nil {
		return nil, nil
	}

	// Drop completed watches from the front of the queue without retaining pointers.
	for len(st.flights) > 0 && st.flights[0].Done(st.dev) {
		st.flights[0] = nil
		st.flights = st.flights[1:]
	}
	// Wait on the batch before the most recent so at most one batch stays queued behind the GPU.
	if len(st.flights) < 2 {
		return nil, nil
	}
	return st.dev, st.flights[len(st.flights)-2]
}

func (g *LiveGpu) present(st *runState) {
	if st.gpu == nil || st.dev == nil {
		return
	}
	for _, key := range st.keys {
		if st.gpu.Error(key) != nil {
			continue
		}
		canvas := st.gpu.Canvas(key)
		if canvas == nil {
			continue
		}
		opaque := canvas.Alpha == basegpu.AlphaOpaque
		prev, seen := st.versions[key]
		if seen && prev.version == canvas.Version {
			continue
		}
		st.versions[key] = canvasVersion{version: canvas.Version, opaque: opaque, told: true}

		// Hand the new frame to the surfaces and tell the host when the canvas goes live.
		started := time.Now()
		g.surfaces.Present(key, Frame{Texture: canvas.Texture, Alpha: canvas.Alpha, Dev: st.dev})
		g.surfaces.RecordPresent(float64(time.Since(started).Microseconds()))
		if !seen || !prev.told || prev.opaque != opaque {
			k := key
			g.tell(&k, LiveCanvasState(opaque))
		}
	}
}

// Finish flushes any work held while waiting for a device so errors are surfaced before a run exits.
func (g *LiveGpu) Finish() {
	// Check whether any operations are waiting on device readiness.
	g.stateMu.Lock()
	hasHeld := g.state.held != nil
	g.stateMu.Unlock()
	if !hasHeld {
		return
	}

	// Ensure the device is acquired, then replay held work.
	_, _ = g.devices.Get()
	g.replaced.Store(false)
	g.replace()
}

// Ended releases all GPU engine resources and detaches surfaces when a run terminates.
func (g *LiveGpu) Ended() {
	// Clear per-run GPU state under lock before stopping surfaces.
	g.stateMu.Lock()
	g.state.gpu = nil
	g.state.dev = nil
	g.state.held = nil
	g.stateMu.Unlock()
	g.surfaces.Stop()
}

// Batch replays a guest-posted GPU batch now or queues it while waiting for a device.
func (g *LiveGpu) Batch(ops []Arg, data []byte) {
	// Pace against in-flight GPU work outside the state lock.
	var at *core.Location
	if g.ctx != nil {
		at = g.ctx.PostLocation()
	}
	g.stateMu.Lock()
	dev, watch := g.inFlight(&g.state)
	g.stateMu.Unlock()
	if dev != nil && watch != nil {
		g.devices.Settle(dev, watch, func() bool {
			return g.ctx != nil && g.ctx.Interrupted()
		})
	}

	// Queue the batch if awaiting a device, otherwise replay immediately.
	g.stateMu.Lock()
	defer g.stateMu.Unlock()
	if g.state.held != nil {
		*g.state.held = append(*g.state.held, heldOp{
			kind:  heldBatch,
			ops:   append([]Arg(nil), ops...),
			bytes: append([]byte(nil), data...),
			at:    at,
		})
		return
	}
	g.batchIn(&g.state, ops, data, at)
}

// ShapeError reports a malformed GPU batch posted by the guest program.
func (g *LiveGpu) ShapeError(ops []Arg, hasOps bool, message string) {
	// Take the post location, then hold the error while operations are held or
	// report it now.
	var at *core.Location
	if g.ctx != nil {
		at = g.ctx.PostLocation()
	}
	g.stateMu.Lock()
	defer g.stateMu.Unlock()
	if g.state.held != nil {
		var copied []Arg
		if hasOps {
			copied = append([]Arg(nil), ops...)
		}
		*g.state.held = append(*g.state.held, heldOp{
			kind:    heldShape,
			ops:     copied,
			hasOps:  hasOps,
			message: message,
			at:      at,
		})
		return
	}
	g.shapeIn(&g.state, ops, hasOps, message, at)
}

// EndFrame marks the end of a frame's GPU submissions.
func (g *LiveGpu) EndFrame() {
	// Queue if holding, otherwise notify the active engine.
	g.stateMu.Lock()
	defer g.stateMu.Unlock()
	if g.state.held != nil {
		*g.state.held = append(*g.state.held, heldOp{kind: heldEndFrame})
		return
	}
	if g.state.gpu != nil {
		g.state.gpu.EndFrame()
		g.frameEndLoss(&g.state)
	}
}

// frameEndLoss loses the device now if a test asked for a loss at this frame's end.
func (g *LiveGpu) frameEndLoss(st *runState) {
	if takeLoseAtFrameEnd() == 0 || st.gpu == nil {
		return
	}
	st.gpu.Lost()
	if st.dev != nil {
		st.dev.Destroy()
		g.devices.Poll(st.dev, false)
	}
}

// Canvases updates the active set of GPU canvas keys the program may draw into.
func (g *LiveGpu) Canvases(keys []string) {
	// Queue if holding, otherwise reconcile active canvases immediately.
	g.stateMu.Lock()
	defer g.stateMu.Unlock()
	if g.state.held != nil {
		*g.state.held = append(*g.state.held, heldOp{
			kind: heldCanvases,
			keys: append([]string(nil), keys...),
		})
		return
	}
	canvasesIn(&g.state, g.surfaces, keys)
}

// Resize updates the target dimensions for canvas key.
func (g *LiveGpu) Resize(key string, width, height uint32) {
	// Queue if holding, otherwise apply the resize to the active engine.
	g.stateMu.Lock()
	defer g.stateMu.Unlock()
	if g.state.held != nil {
		*g.state.held = append(*g.state.held, heldOp{
			kind:   heldResize,
			key:    key,
			width:  width,
			height: height,
		})
		return
	}
	resizeIn(&g.state, key, width, height)
}

// canvasesIn makes keys the run's canvas list. A dropped canvas loses its engine target, its
// version, and its presented frame, so nothing stale is kept or shown again; an added canvas
// starts at its last known size with its current version as an untold baseline.
func canvasesIn(st *runState, surfaces *SurfaceManager, keys []string) {
	// Build lookup sets so canvas reconciliation runs in O(n) instead of O(n^2).
	newSet := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		newSet[k] = struct{}{}
	}
	oldSet := make(map[string]struct{}, len(st.keys))
	for _, oldKey := range st.keys {
		oldSet[oldKey] = struct{}{}
		if _, kept := newSet[oldKey]; !kept {
			surfaces.Remove(oldKey)
			if st.gpu != nil {
				st.gpu.Remove(oldKey)
			}
		}
	}
	for k := range st.versions {
		if _, kept := newSet[k]; !kept {
			delete(st.versions, k)
		}
	}

	// Initialize newly added canvases at their last known size, recording their baseline version.
	if st.gpu != nil {
		for _, newKey := range keys {
			if _, existed := oldSet[newKey]; existed {
				continue
			}
			sz := st.sizes[newKey]
			st.gpu.Resize(newKey, sz.width, sz.height)
			if canvas := st.gpu.Canvas(newKey); canvas != nil {
				st.versions[newKey] = canvasVersion{version: canvas.Version}
			}
		}
	}
	st.keys = append([]string(nil), keys...)
}

func resizeIn(st *runState, key string, width, height uint32) {
	st.sizes[key] = canvasSize{width: width, height: height}
	if st.gpu != nil && slices.Contains(st.keys, key) {
		st.gpu.Resize(key, width, height)
	}
}

// Lost handles an asynchronous device-loss callback from the device manager.
func (g *LiveGpu) Lost(reason, message string) {
	// Opportunistically mark the engine lost without blocking a replaying run thread.
	if g.stateMu.TryLock() {
		if g.state.gpu != nil {
			g.state.gpu.Lost()
		}
		g.stateMu.Unlock()
	}
	g.lossMu.Lock()
	g.loss = &lossEvent{reason: reason, message: message}
	g.lossMu.Unlock()
	if g.ctx != nil {
		g.ctx.Wake()
	}
}

// Replaced handles an asynchronous notification that a replacement GPU device is ready.
func (g *LiveGpu) Replaced() {
	g.replaced.Store(true)
	if g.ctx != nil {
		g.ctx.Wake()
	}
}

// Tick polls the active GPU engine for hung submissions without blocking a replaying run thread.
func (g *LiveGpu) Tick() {
	// A test's pending frame-end loss must find that frame's work not seen finished.
	if loseAtFrameEnd.Load() != 0 {
		return
	}
	if !g.stateMu.TryLock() {
		return
	}
	var hangErr *GpuError
	if g.state.gpu != nil {
		hangErr = g.state.gpu.Poll()
	}
	g.stateMu.Unlock()
	if hangErr != nil {
		g.hangsMu.Lock()
		g.hangs = append(g.hangs, hangErr)
		g.hangsMu.Unlock()
		if g.ctx != nil {
			g.ctx.Wake()
		}
	}
}

// Attach binds a host surface to canvas key and notifies the program when a non-zero size changes.
func (g *LiveGpu) Attach(key string, surface *GpuSurface, width, height uint32) {
	// Clamp to valid dimensions and deliver a canvas size event only on real non-zero changes.
	clampedW, clampedH := ClampSize(max(width, 1), max(height, 1))
	size := canvasSize{width: clampedW, height: clampedH}
	changed := false
	if width > 0 && height > 0 {
		g.sentMu.Lock()
		prev, existed := g.sent[key]
		if !existed || prev != size {
			g.sent[key] = size
			changed = true
		}
		g.sentMu.Unlock()
	}
	if changed && g.ctx != nil {
		g.ctx.Deliver(core.ObjectValue(
			core.ObjectField{Key: "type", Value: core.StringValue("canvas")},
			core.ObjectField{Key: "key", Value: core.StringValue(key)},
			core.ObjectField{Key: "width", Value: core.NumberValue(float64(size.width))},
			core.ObjectField{Key: "height", Value: core.NumberValue(float64(size.height))},
		))
	}
	g.surfaces.Attach(key, surface, width, height)
}

// Detach unbinds the host surface for canvas key.
func (g *LiveGpu) Detach(key string) {
	g.surfaces.Detach(key)
}

// Stats returns GPU replay and presentation statistics.
func (g *LiveGpu) Stats() GpuStats {
	return g.surfaces.Stats()
}

// Pixels returns readback pixels for canvas key if available.
func (g *LiveGpu) Pixels(key string) (uint32, uint32, []byte, bool) {
	return g.surfaces.Pixels(key)
}

func lostMessage(reason, message string) core.HostValue {
	fields := []core.ObjectField{
		{Key: "type", Value: core.StringValue("gpu")},
		{Key: "lost", Value: core.StringValue(reason)},
	}
	if message != "" {
		fields = append(fields, core.ObjectField{Key: "message", Value: core.StringValue(message)})
	}
	return core.ObjectValue(fields...)
}
