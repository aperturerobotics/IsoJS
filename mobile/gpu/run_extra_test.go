package gpu

import (
	"errors"
	"sync"
	"testing"

	"github.com/aperturerobotics/isojs/core"
	basegpu "github.com/aperturerobotics/isojs/gpu"
)

// ctlEngine extends fakeEngine with recorded calls and a configurable reset failure.
type ctlEngine struct {
	*fakeEngine
	resetErr  *GpuError
	resets    int
	removed   []string
	resized   []string
	shapeOps  [][]Arg
	shapeMsgs []string
	pollHook  func()
}

func newCtlEngine() *ctlEngine {
	return &ctlEngine{fakeEngine: newFakeEngine("bgra8unorm")}
}

func (e *ctlEngine) Reset(_ *Dev) *GpuError {
	e.resets++
	return e.resetErr
}

func (e *ctlEngine) Remove(key string) {
	e.removed = append(e.removed, key)
	e.fakeEngine.Remove(key)
}

func (e *ctlEngine) Resize(key string, w, h uint32) {
	e.resized = append(e.resized, key)
	e.fakeEngine.Resize(key, w, h)
}

func (e *ctlEngine) ShapeError(ops []Arg, msg string) *GpuError {
	e.shapeOps = append(e.shapeOps, ops)
	e.shapeMsgs = append(e.shapeMsgs, msg)
	return e.shapeErr
}

func (e *ctlEngine) Poll() *GpuError {
	if e.pollHook != nil {
		e.pollHook()
	}
	return e.pollErr
}

// ctlDevices is a DeviceManager whose every answer a test controls.
type ctlDevices struct {
	mu        sync.Mutex
	ready     bool
	errMsg    string
	dev       *Dev
	current   *Dev
	getErr    error
	format    string
	formatErr error
	watch     bool
	watches   []*Watch
	gets      int
	polls     int
	pollHook  func()
	settled   []*Watch
	interrupt []bool
	listener  LossListener
}

func (d *ctlDevices) Prepare() {}

func (d *ctlDevices) Subscribe(l LossListener) { d.listener = l }

func (d *ctlDevices) Ready() (*Dev, string, bool) { return d.dev, d.errMsg, d.ready }

func (d *ctlDevices) Get() (*Dev, error) {
	d.gets++
	if d.getErr != nil {
		return nil, d.getErr
	}
	return d.dev, nil
}

func (d *ctlDevices) Current() *Dev { return d.current }

func (d *ctlDevices) Format() (string, error) { return d.format, d.formatErr }

func (d *ctlDevices) WatchSubmit(_ *Dev) *Watch {
	if !d.watch {
		return nil
	}
	w := &Watch{}
	d.watches = append(d.watches, w)
	return w
}

func (d *ctlDevices) Poll(_ *Dev, _ bool) {
	d.polls++
	if d.pollHook != nil {
		d.pollHook()
	}
}

func (d *ctlDevices) Settle(_ *Dev, w *Watch, interrupted func() bool) {
	d.mu.Lock()
	d.settled = append(d.settled, w)
	d.interrupt = append(d.interrupt, interrupted())
	d.mu.Unlock()
}

// devFor returns a device whose engine factory hands out eng.
func devFor(eng GpuEngine) *Dev {
	return &Dev{Generation: 1, Format: "bgra8unorm", Engine: func(string) (GpuEngine, error) { return eng, nil }}
}

// readyRun returns a run whose engine started at Input, with canvases keys.
func readyRun(t *testing.T, keys ...string) (*LiveGpu, *fakeContext, *ctlDevices, *ctlEngine) {
	t.Helper()
	eng := newCtlEngine()
	dev := devFor(eng)
	mgr := &ctlDevices{ready: true, dev: dev, current: dev, format: "bgra8unorm"}
	ctx := &fakeContext{}
	live := New(ctx, mgr)
	live.Input()
	if live.state.gpu == nil {
		t.Fatal("engine did not start")
	}
	if len(keys) > 0 {
		live.Canvases(keys)
	}
	return live, ctx, mgr, eng
}

// waitingRun returns a run still waiting for its first device.
func waitingRun(t *testing.T) (*LiveGpu, *fakeContext, *ctlDevices) {
	t.Helper()
	mgr := &ctlDevices{format: "bgra8unorm"}
	ctx := &fakeContext{}
	live := New(ctx, mgr)
	live.Input()
	if live.state.held == nil || !live.state.waiting {
		t.Fatal("run is not waiting for a device")
	}
	return live, ctx, mgr
}

// makeReady makes mgr's device ready with eng.
func makeReady(mgr *ctlDevices, eng GpuEngine) {
	dev := devFor(eng)
	mgr.ready, mgr.dev, mgr.current = true, dev, dev
}

func statesOf(ctx *fakeContext, kind GpuCanvasStateKind) []canvasEvent {
	var out []canvasEvent
	for _, s := range ctx.states {
		if s.state.State == kind {
			out = append(out, s)
		}
	}
	return out
}

func keyOf(e canvasEvent) string {
	if e.key == nil {
		return "<all>"
	}
	return *e.key
}

func lostMessages(ctx *fakeContext) []core.HostValue {
	var out []core.HostValue
	for _, m := range ctx.messages {
		if v, ok := m.Get("type"); ok && v.Str == "gpu" {
			out = append(out, m)
		}
	}
	return out
}

func TestLiveGpuSurfaceAccessors(t *testing.T) {
	live, ctx, _, _ := readyRun(t, "c")

	// Surfaces is the run's one manager.
	if live.Surfaces() == nil || live.Surfaces() != live.surfaces {
		t.Fatal("Surfaces should return the run's manager")
	}

	// A surface not laid out yet attaches without telling the program a size.
	surf := &GpuSurface{}
	live.Attach("c", surf, 0, 0)
	if len(ctx.messages) != 0 {
		t.Fatalf("zero size should not deliver, got %d", len(ctx.messages))
	}
	if _, ok := live.surfaces.attached["c"]; !ok {
		t.Fatal("surface should be attached")
	}
	live.Attach("c", surf, 10, 0)
	if len(ctx.messages) != 0 {
		t.Fatal("a zero height should not deliver")
	}

	// A real size is told clamped, and again only when it changes.
	live.Attach("c", surf, 20000, 30)
	live.Attach("c", surf, 20000, 30)
	live.Attach("c", surf, 9000, 30)
	if len(ctx.messages) != 1 {
		t.Fatalf("clamped duplicate sizes should deliver once, got %d", len(ctx.messages))
	}
	msg := ctx.messages[0]
	typ, _ := msg.Get("type")
	key, _ := msg.Get("key")
	w, _ := msg.Get("width")
	h, _ := msg.Get("height")
	if typ.Str != "canvas" || key.Str != "c" || w.Number != float64(MaxCanvasDimension) || h.Number != 30 {
		t.Fatalf("unexpected canvas message %+v", msg)
	}
	live.Attach("c", surf, 40, 30)
	if len(ctx.messages) != 2 {
		t.Fatal("a changed size should deliver")
	}

	// Without a context, attaching still registers the surface.
	bare := New(nil, &ctlDevices{})
	bare.Attach("x", surf, 5, 5)
	if _, ok := bare.surfaces.attached["x"]; !ok {
		t.Fatal("surface should attach without a context")
	}

	// Detach forgets the surface and its frame.
	live.surfaces.Present("c", Frame{})
	live.Detach("c")
	if _, ok := live.surfaces.attached["c"]; ok {
		t.Fatal("surface should be detached")
	}
	if _, ok := live.surfaces.frames["c"]; ok {
		t.Fatal("frame should be dropped on detach")
	}

	// Stats count replayed batches and presented frames.
	live.Batch(nil, nil)
	st := live.Stats()
	if st.Batches != 1 || st.Presents != 1 {
		t.Fatalf("unexpected stats %+v", st)
	}

	// Pixels are absent until read back, then copied out.
	if _, _, _, ok := live.Pixels("c"); ok {
		t.Fatal("no pixels expected")
	}
	live.surfaces.pixels["c"] = pixelBuffer{width: 2, height: 1, data: []byte{1, 2, 3, 4, 5, 6, 7, 8}}
	pw, ph, data, ok := live.Pixels("c")
	if !ok || pw != 2 || ph != 1 || len(data) != 8 {
		t.Fatalf("unexpected pixels %d %d %v %v", pw, ph, data, ok)
	}
	data[0] = 99
	if live.surfaces.pixels["c"].data[0] != 1 {
		t.Fatal("Pixels should return a copy")
	}
}

func TestLiveGpuFinishAndEnded(t *testing.T) {
	// With nothing held, Finish does not touch the device.
	live, _, mgr, eng := readyRun(t, "c")
	gets := mgr.gets
	live.Finish()
	if mgr.gets != gets {
		t.Fatal("Finish without held work should not get the device")
	}

	// Ended drops the engine, device, held work and every surface.
	live.Attach("c", &GpuSurface{}, 4, 4)
	live.surfaces.RecordFailure("c", "gone")
	live.Ended()
	if live.state.gpu != nil || live.state.dev != nil || live.state.held != nil {
		t.Fatal("Ended should clear run state")
	}
	if len(live.surfaces.attached) != 0 || len(live.surfaces.DrainFailures()) != 0 {
		t.Fatal("Ended should stop surfaces")
	}
	applied := eng.applied
	live.Batch(nil, nil)
	live.EndFrame()
	if eng.applied != applied {
		t.Fatal("an ended run should not replay")
	}

	// Finish on a waiting run gets the device and replays what was held, cancelling a pending replace.
	w, ctx, wmgr := waitingRun(t)
	weng := newCtlEngine()
	w.Canvases([]string{"c"})
	w.Batch(nil, nil)
	makeReady(wmgr, weng)
	w.Replaced()
	w.Finish()
	if wmgr.gets != 1 || weng.applied != 1 || w.state.held != nil {
		t.Fatalf("Finish should replay held work (gets=%d applied=%d)", wmgr.gets, weng.applied)
	}
	if w.replaced.Load() {
		t.Fatal("Finish should consume the replacement")
	}
	if len(statesOf(ctx, CanvasLive)) != 1 {
		t.Fatalf("held batch should present, got %+v", ctx.states)
	}

	// Finish when no device could be made tells the program it lost the GPU it was promised.
	f, fctx, fmgr := waitingRun(t)
	fmgr.getErr = errors.New("no adapter")
	f.Batch(nil, nil)
	f.Finish()
	lost := lostMessages(fctx)
	if len(lost) != 1 {
		t.Fatalf("expected one lost message, got %d", len(lost))
	}
	if m, _ := lost[0].Get("message"); m.Str != "no GPU device could be made" {
		t.Fatalf("unexpected lost message %+v", lost[0])
	}
	un := statesOf(fctx, CanvasUnavailable)
	if len(un) != 1 || un[0].key != nil || un[0].state.Reason != "no GPU device could be made" {
		t.Fatalf("expected unavailable, got %+v", fctx.states)
	}
}

func TestLiveGpuShapeError(t *testing.T) {
	// With an active engine, a shape error stops canvases at the post location.
	live, ctx, _, eng := readyRun(t, "a", "b")
	ctx.loc = &core.Location{Line: 3, Column: 9}
	eng.shapeErr = &GpuError{Kind: GpuErrorProgram, Message: "bad batch", Canvases: Stops{Canvases: []string{"a", "b"}}}
	live.ShapeError([]Arg{{Tag: "x"}}, true, "bad batch")
	stops := statesOf(ctx, CanvasStopped)
	if len(stops) != 2 {
		t.Fatalf("expected two stops, got %+v", ctx.states)
	}
	first := stops[0].state
	if keyOf(stops[0]) != "a" || !first.Report || first.Message != "bad batch" || *first.Line != 3 || *first.Column != 9 {
		t.Fatalf("unexpected first stop %+v", first)
	}
	if keyOf(stops[1]) != "b" || stops[1].state.Report {
		t.Fatalf("only the first stop reports, got %+v", stops[1].state)
	}
	if len(eng.shapeOps[0]) != 1 {
		t.Fatal("ops should be passed when present")
	}

	// Without ops, the engine sees none; an engine that finds no fault tells nothing.
	eng.shapeErr = nil
	live.ShapeError([]Arg{{Tag: "ignored"}}, false, "not a list")
	if eng.shapeOps[1] != nil || eng.shapeMsgs[1] != "not a list" {
		t.Fatalf("ops should be nil without hasOps, got %v", eng.shapeOps[1])
	}
	if len(statesOf(ctx, CanvasStopped)) != 2 {
		t.Fatal("a nil shape error should tell nothing")
	}

	// While waiting, shape errors are held (ops copied) and replayed in order.
	w, wctx, wmgr := waitingRun(t)
	ops := []Arg{{Tag: "orig"}}
	w.ShapeError(ops, true, "held one")
	w.ShapeError(ops, false, "held two")
	ops[0].Tag = "mutated"
	weng := newCtlEngine()
	weng.shapeErr = &GpuError{Kind: GpuErrorClient, Message: "client", Canvases: Stops{All: true}}
	makeReady(wmgr, weng)
	w.Replaced()
	w.Due()
	if len(weng.shapeOps) != 2 || weng.shapeOps[0][0].Tag != "orig" || weng.shapeOps[1] != nil {
		t.Fatalf("held shape errors replayed wrongly: %+v", weng.shapeOps)
	}
	if weng.shapeMsgs[0] != "held one" || weng.shapeMsgs[1] != "held two" {
		t.Fatalf("held messages out of order: %v", weng.shapeMsgs)
	}
	if st := statesOf(wctx, CanvasStopped); len(st) != 2 || st[0].key != nil || st[0].state.Report {
		t.Fatalf("client stops should not report, got %+v", st)
	}

	// Unavailable or ended runs ignore shape errors.
	u := New(&fakeContext{}, &ctlDevices{ready: true, errMsg: "no gpu"})
	u.Input()
	u.ShapeError(nil, false, "x")
	if n := len(statesOf(u.ctx.(*fakeContext), CanvasStopped)); n != 0 {
		t.Fatalf("unavailable run should not stop, got %d", n)
	}
	live.Ended()
	live.ShapeError(nil, false, "after end")
	if len(eng.shapeMsgs) != 2 {
		t.Fatal("ended run should not reach the engine")
	}
}

func TestLiveGpuTick(t *testing.T) {
	// An idle tick polls without waking anyone.
	live, ctx, _, eng := readyRun(t, "c")
	polls := 0
	eng.pollHook = func() { polls++ }
	live.Tick()
	if polls != 1 || ctx.wakes != 0 || len(live.hangs) != 0 {
		t.Fatalf("idle tick should only poll (polls=%d wakes=%d)", polls, ctx.wakes)
	}

	// A hang is queued, wakes the run, and is told as a stop at Due without a location.
	ctx.loc = &core.Location{Line: 1, Column: 1}
	eng.pollErr = &GpuError{Kind: GpuErrorProgram, Message: "hung", Canvases: Stops{All: true}}
	live.Tick()
	if ctx.wakes != 1 || len(live.hangs) != 1 {
		t.Fatalf("hang should wake once, got wakes=%d hangs=%d", ctx.wakes, len(live.hangs))
	}
	live.Due()
	st := statesOf(ctx, CanvasStopped)
	if len(st) != 1 || st[0].key != nil || !st[0].state.Report || st[0].state.Line != nil || st[0].state.Message != "hung" {
		t.Fatalf("unexpected hang stop %+v", st)
	}
	if len(live.hangs) != 0 {
		t.Fatal("Due should drain hangs")
	}

	// A busy run thread is not waited for.
	live.stateMu.Lock()
	live.Tick()
	live.stateMu.Unlock()
	if polls != 2 {
		t.Fatalf("a locked run should not be polled, polls=%d", polls)
	}

	// A pending frame-end loss skips polling.
	GpuLoseDeviceAtFrameEnd(false)
	live.Tick()
	takeLoseAtFrameEnd()
	if polls != 2 {
		t.Fatal("a pending frame-end loss should skip polling")
	}

	// Without an engine or a context, a tick does nothing.
	bare := New(nil, &ctlDevices{})
	bare.Tick()
	if len(bare.hangs) != 0 {
		t.Fatal("no engine, no hang")
	}
	noCtx, _, _, neng := readyRun(t)
	noCtx.ctx = nil
	neng.pollErr = &GpuError{Kind: GpuErrorClient, Message: "hung"}
	noCtx.Tick()
	if len(noCtx.hangs) != 1 {
		t.Fatal("a hang is queued without a context")
	}
}

func TestLiveGpuStopped(t *testing.T) {
	ctx := &fakeContext{}
	live := New(ctx, &ctlDevices{})

	// A program error on every canvas reports, with the program position.
	live.stopped(&GpuError{Kind: GpuErrorProgram, Message: "p", Canvases: Stops{All: true}}, &core.Location{Line: 7, Column: 2})
	s := ctx.states[0]
	if s.key != nil || !s.state.Report || s.state.Kind != GpuErrorProgram || *s.state.Line != 7 || *s.state.Column != 2 {
		t.Fatalf("unexpected all stop %+v", s)
	}

	// A client error never reports, even for every canvas.
	live.stopped(&GpuError{Kind: GpuErrorClient, Message: "c", Canvases: Stops{All: true}}, nil)
	s = ctx.states[1]
	if s.state.Report || s.state.Kind != GpuErrorClient || s.state.Line != nil || s.state.Column != nil {
		t.Fatalf("client stop should not report %+v", s)
	}

	// Per canvas, only the first program stop reports; client stops never do.
	live.stopped(&GpuError{Kind: GpuErrorProgram, Message: "p", Canvases: Stops{Canvases: []string{"x", "y"}}}, nil)
	live.stopped(&GpuError{Kind: GpuErrorClient, Message: "c", Canvases: Stops{Canvases: []string{"z"}}}, nil)
	got := ctx.states[2:]
	if keyOf(got[0]) != "x" || !got[0].state.Report || keyOf(got[1]) != "y" || got[1].state.Report || keyOf(got[2]) != "z" || got[2].state.Report {
		t.Fatalf("unexpected per-canvas stops %+v", got)
	}

	// No canvases, nothing told; no context, no panic.
	live.stopped(&GpuError{Kind: GpuErrorProgram, Message: "none"}, nil)
	if len(ctx.states) != 5 {
		t.Fatalf("no canvases should tell nothing, got %d", len(ctx.states))
	}
	New(nil, &ctlDevices{}).stopped(&GpuError{Canvases: Stops{All: true}}, nil)
}

func TestLiveGpuInFlightAndBatch(t *testing.T) {
	live, ctx, mgr, eng := readyRun(t, "c")

	// No device: nothing in flight.
	if d, w := live.inFlight(&runState{}); d != nil || w != nil {
		t.Fatal("no device should have nothing in flight")
	}

	// Without watches, batches never wait.
	live.Batch(nil, nil)
	live.Batch(nil, nil)
	if len(mgr.settled) != 0 || len(live.state.flights) != 0 {
		t.Fatal("no watches should never settle")
	}

	// With watches, the third batch waits on the one before the latest.
	mgr.watch = true
	live.Batch(nil, nil)
	live.Batch(nil, nil)
	if len(live.state.flights) != 2 {
		t.Fatalf("expected two flights, got %d", len(live.state.flights))
	}
	live.Batch(nil, nil)
	if len(mgr.settled) != 1 || mgr.settled[0] != mgr.watches[0] || mgr.interrupt[0] {
		t.Fatalf("expected a settle on the older watch, got %+v", mgr.settled)
	}

	// Finished watches are dropped from the front; one left means no wait.
	for _, w := range mgr.watches[:2] {
		w.Complete()
	}
	if d, w := live.inFlight(&live.state); d != nil || w != nil || len(live.state.flights) != 1 {
		t.Fatalf("finished watches should be dropped, %d left", len(live.state.flights))
	}
	live.state.flights = append(live.state.flights, &Watch{}, &Watch{})
	if d, w := live.inFlight(&live.state); d == nil || w != live.state.flights[1] {
		t.Fatal("expected the second-latest watch")
	}

	// A failed batch stops canvases at the post location and still records its watch.
	ctx.loc = &core.Location{Line: 4, Column: 5}
	eng.applyErr = &GpuError{Kind: GpuErrorProgram, Message: "bad op", Canvases: Stops{Canvases: []string{"c"}}}
	flights := len(live.state.flights)
	polls := mgr.polls
	live.batchIn(&live.state, nil, nil, ctx.loc)
	st := statesOf(ctx, CanvasStopped)
	if len(st) != 1 || !st[0].state.Report || *st[0].state.Line != 4 {
		t.Fatalf("expected a reported stop, got %+v", st)
	}
	if mgr.polls != polls+1 || len(live.state.flights) != flights+1 {
		t.Fatal("a failed batch should poll and keep its watch")
	}

	// A failure explained by a device loss is left to the loss.
	mgr.pollHook = func() { live.Lost("destroyed", "") }
	before := len(ctx.states)
	live.stateMu.Lock()
	live.batchIn(&live.state, nil, nil, nil)
	live.stateMu.Unlock()
	if len(ctx.states) != before {
		t.Fatal("a loss should explain the failure without a stop")
	}
	if eng.lostCount != 0 {
		t.Fatal("Lost should not block on the replaying run thread")
	}
	mgr.pollHook = nil

	// Without an engine, a batch is dropped; without a device, it neither watches nor presents.
	live.batchIn(&runState{}, nil, nil, nil)
	eng.applyErr = nil
	applied := eng.applied
	noDev := runState{gpu: eng, versions: map[string]canvasVersion{}}
	live.batchIn(&noDev, nil, nil, nil)
	if eng.applied != applied+1 || len(noDev.flights) != 0 || len(noDev.versions) != 0 {
		t.Fatal("a device-less batch should apply without watching or presenting")
	}

	// Held batches copy their ops and bytes.
	w, _, wmgr := waitingRun(t)
	ops := []Arg{{Tag: "a"}}
	data := []byte{1}
	w.Batch(ops, data)
	ops[0].Tag, data[0] = "b", 2
	h := (*w.state.held)[0]
	if h.kind != heldBatch || h.ops[0].Tag != "a" || h.bytes[0] != 1 {
		t.Fatalf("held batch should be copied, got %+v", h)
	}
	_ = wmgr

	// A nil context neither locates nor interrupts.
	n, _, nmgr, _ := readyRun(t)
	n.ctx = nil
	nmgr.watch = true
	n.Batch(nil, nil)
	n.Batch(nil, nil)
	n.Batch(nil, nil)
	if len(nmgr.interrupt) != 1 || nmgr.interrupt[0] {
		t.Fatal("expected one uninterrupted settle")
	}
}

func TestLiveGpuPresent(t *testing.T) {
	live, ctx, _, eng := readyRun(t, "ok", "err", "none")

	// Errored canvases and canvases without a texture are skipped.
	eng.errors["err"] = &GpuError{Message: "stopped"}
	delete(eng.canvases, "none")
	eng.canvases["ok"].Alpha = basegpu.AlphaPremultiplied
	live.Batch(nil, nil)
	live2 := statesOf(ctx, CanvasLive)
	if len(live2) != 1 || keyOf(live2[0]) != "ok" || live2[0].state.Opaque {
		t.Fatalf("expected one translucent live canvas, got %+v", live2)
	}

	// An unchanged version is not presented again; a changed opacity is told again.
	live.present(&live.state)
	if live.Stats().Presents != 1 {
		t.Fatal("same version should not present again")
	}
	eng.canvases["ok"].Alpha = basegpu.AlphaOpaque
	live.Batch(nil, nil)
	live2 = statesOf(ctx, CanvasLive)
	if len(live2) != 2 || !live2[1].state.Opaque {
		t.Fatalf("opacity change should be told, got %+v", live2)
	}
	live.Batch(nil, nil)
	if len(statesOf(ctx, CanvasLive)) != 2 || live.Stats().Presents != 3 {
		t.Fatal("a new version of the same opacity presents without telling")
	}
}

func TestLiveGpuSavedAndRestored(t *testing.T) {
	stops := SavedStops{
		All:      &SavedStop{Kind: GpuErrorProgram, Message: "all"},
		Canvases: map[string]SavedStop{"b": {Kind: GpuErrorClient, Message: "b"}, "a": {Kind: GpuErrorProgram, Message: "a"}},
	}

	// A fresh run saves nothing.
	empty := New(&fakeContext{}, &ctlDevices{})
	if last, s := empty.Saved(); last != 0 || s.All != nil || s.Canvases != nil {
		t.Fatal("fresh run should save nothing")
	}

	// With a ready device, the snapshot applies at once and its stops are told unreported, sorted.
	eng := newCtlEngine()
	dev := devFor(eng)
	ctx := &fakeContext{}
	live := New(ctx, &ctlDevices{ready: true, dev: dev, current: dev})
	live.Resize("a", 30, 40)
	live.Restored(42, []string{"a", "b"}, stops)
	if eng.lastHandle != 42 || eng.stops.All == nil || len(eng.stops.Canvases) != 2 {
		t.Fatalf("snapshot not applied: %+v", eng.stops)
	}
	if len(eng.resized) != 2 || eng.canvases["a"].Texture.Width() != 30 {
		t.Fatalf("restored canvases should be resized, got %v", eng.resized)
	}
	if len(lostMessages(ctx)) != 1 {
		t.Fatal("restored run should hear of a loss")
	}
	st := statesOf(ctx, CanvasStopped)
	if len(st) != 3 || keyOf(st[0]) != "<all>" || keyOf(st[1]) != "a" || keyOf(st[2]) != "b" || st[1].state.Report {
		t.Fatalf("unexpected restored stops %+v", st)
	}
	if last, s := live.Saved(); last != 42 || s.Canvases["a"].Message != "a" {
		t.Fatal("Saved should read the live engine")
	}

	// While waiting, the snapshot is saved as given and applied when the device comes.
	wmgr := &ctlDevices{}
	wctx := &fakeContext{}
	w := New(wctx, wmgr)
	w.Restored(9, []string{"a"}, stops)
	last, saved := w.Saved()
	if last != 9 || saved.All == nil || saved.Canvases["b"].Message != "b" {
		t.Fatal("Saved should return the pending snapshot")
	}
	saved.Canvases["b"] = SavedStop{Message: "changed"}
	if _, again := w.Saved(); again.Canvases["b"].Message != "b" {
		t.Fatal("Saved should return a copy")
	}
	if len(wctx.states) != 0 || w.state.held == nil {
		t.Fatal("waiting restore should hold without telling stops")
	}
	weng := newCtlEngine()
	makeReady(wmgr, weng)
	w.Replaced()
	w.Due()
	if weng.lastHandle != 9 || len(statesOf(wctx, CanvasStopped)) != 3 || w.state.restore != nil {
		t.Fatal("snapshot should apply on the new device")
	}

	// A waiting restore whose device fails is not told a second loss.
	fmgr := &ctlDevices{}
	fctx := &fakeContext{}
	f := New(fctx, fmgr)
	f.Restored(1, nil, SavedStops{})
	fmgr.ready, fmgr.errMsg = true, "adapter failed"
	f.Replaced()
	f.Due()
	if len(lostMessages(fctx)) != 1 {
		t.Fatalf("restored run should hear of one loss, got %d", len(lostMessages(fctx)))
	}
	if un := statesOf(fctx, CanvasUnavailable); len(un) != 1 || un[0].state.Reason != "adapter failed" {
		t.Fatalf("expected unavailable with the ready error, got %+v", fctx.states)
	}

	// A device that failed already, or cannot start, leaves the run unavailable.
	cases := []struct {
		name string
		mgr  *ctlDevices
		want string
	}{
		{"ready error", &ctlDevices{ready: true, errMsg: "broken"}, "broken"},
		{"get error", &ctlDevices{ready: true, getErr: errors.New("get failed")}, "get failed"},
		{"no engine", &ctlDevices{ready: true, dev: &Dev{}}, errNoEngine.Error()},
		{"engine error", &ctlDevices{ready: true, dev: &Dev{Engine: func(string) (GpuEngine, error) { return nil, errors.New("engine failed") }}}, "engine failed"},
	}
	for _, tc := range cases {
		c := &fakeContext{}
		r := New(c, tc.mgr)
		r.Restored(5, []string{"a"}, stops)
		un := statesOf(c, CanvasUnavailable)
		if len(un) != 1 || un[0].state.Reason != tc.want || len(statesOf(c, CanvasStopped)) != 0 || len(lostMessages(c)) != 1 {
			t.Fatalf("%s: unexpected states %+v", tc.name, c.states)
		}
		if last, _ := r.Saved(); last != 5 {
			t.Fatalf("%s: snapshot should stay saved", tc.name)
		}
	}

	// Without a context, a restore still applies.
	n := New(nil, &ctlDevices{ready: true, dev: devFor(newCtlEngine())})
	n.Restored(3, nil, SavedStops{})
	if last, _ := n.Saved(); last != 3 {
		t.Fatal("restore without a context should apply")
	}
}

func TestLiveGpuCanvasesAndResize(t *testing.T) {
	// Before an engine, canvases and sizes are only remembered.
	w, _, wmgr := waitingRun(t)
	w.Canvases([]string{"a", "b"})
	w.Resize("a", 10, 20)
	w.Resize("b", 30, 40)
	if len(*w.state.held) != 3 || (*w.state.held)[1].kind != heldResize {
		t.Fatal("canvases and resizes should be held while waiting")
	}
	eng := newCtlEngine()
	makeReady(wmgr, eng)
	w.Replaced()
	w.Due()
	if eng.canvases["a"].Texture.Width() != 10 || eng.canvases["b"].Texture.Height() != 40 {
		t.Fatal("held resizes should replay")
	}

	// Active: dropped canvases are removed, new ones start at their last size, stale versions go.
	live, _, _, aeng := readyRun(t, "a", "b")
	live.Resize("c", 7, 8)
	if _, ok := aeng.canvases["c"]; ok {
		t.Fatal("resizing an unlisted canvas should only remember its size")
	}
	live.Resize("a", 5, 6)
	if aeng.canvases["a"].Texture.Width() != 5 {
		t.Fatal("resizing a listed canvas should reach the engine")
	}
	live.Batch(nil, nil)
	live.Canvases([]string{"b", "c"})
	if len(aeng.removed) != 1 || aeng.removed[0] != "a" {
		t.Fatalf("expected a removed, got %v", aeng.removed)
	}
	if aeng.canvases["c"].Texture.Width() != 7 {
		t.Fatal("a new canvas should start at its remembered size")
	}
	if _, ok := live.state.versions["a"]; ok {
		t.Fatal("a removed canvas's version should be dropped")
	}
	if _, ok := live.state.versions["b"]; !ok {
		t.Fatal("a kept canvas's version should remain")
	}

	// Canvases are copied, not aliased.
	keys := []string{"x"}
	live.Canvases(keys)
	keys[0] = "y"
	if live.state.keys[0] != "x" {
		t.Fatal("canvas keys should be copied")
	}

	// An unavailable run still remembers keys and sizes.
	u := New(&fakeContext{}, &ctlDevices{ready: true, errMsg: "none"})
	u.Input()
	u.Canvases([]string{"k"})
	u.Resize("k", 1, 2)
	if u.state.keys[0] != "k" || u.state.sizes["k"] != (canvasSize{1, 2}) {
		t.Fatal("unavailable run should remember canvases")
	}
}

// TestLiveGpuRemovedCanvasFrames checks a dropped canvas's presented frame is released, and a
// re-added canvas is neither presented nor told live until the program draws to it again.
func TestLiveGpuRemovedCanvasFrames(t *testing.T) {
	live, ctx, _, eng := readyRun(t, "a", "b")
	hasFrame := func(key string) bool {
		live.surfaces.mu.Lock()
		defer live.surfaces.mu.Unlock()
		_, ok := live.surfaces.frames[key]
		return ok
	}
	liveEvents := func() int {
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		n := 0
		for _, ev := range ctx.states {
			if ev.key != nil && *ev.key == "a" && ev.state.State == CanvasLive {
				n++
			}
		}
		return n
	}
	live.Batch(nil, nil)
	if !hasFrame("a") || !hasFrame("b") || liveEvents() != 1 {
		t.Fatalf("drawn canvases should present and go live once, a live events = %d", liveEvents())
	}

	// Dropping a releases its frame.
	live.Canvases([]string{"b"})
	if hasFrame("a") {
		t.Fatal("a removed canvas kept its presented frame")
	}

	// Re-adding a and presenting without drawing to it shows nothing stale and tells nothing.
	live.Canvases([]string{"a", "b"})
	live.stateMu.Lock()
	live.present(&live.state)
	live.stateMu.Unlock()
	if hasFrame("a") || liveEvents() != 1 {
		t.Fatalf("a re-added canvas was presented before a draw, a live events = %d", liveEvents())
	}

	// Drawing to it presents it and tells it live again.
	live.Batch(nil, nil)
	if !hasFrame("a") || liveEvents() != 2 || eng.canvases["a"].Version != 2 {
		t.Fatalf("a redrawn canvas should present and go live, a live events = %d", liveEvents())
	}
}

func TestLiveGpuLossAndReplacement(t *testing.T) {
	live, ctx, mgr, eng := readyRun(t, "a", "b", "c")
	eng.errors["c"] = &GpuError{Message: "stopped already"}
	live.Batch(nil, nil)

	// Lost marks the engine, queues the loss and wakes the run.
	live.Lost("destroyed", "driver reset")
	if eng.lostCount != 1 || live.loss == nil || ctx.wakes != 1 {
		t.Fatal("Lost should mark the engine and wake")
	}

	// Due tells the program, then each canvas not stopped already, and starts holding work.
	eng.pollErr = &GpuError{Kind: GpuErrorProgram, Message: "second strike", Canvases: Stops{Canvases: []string{"a"}}}
	live.Due()
	eng.pollErr = nil
	lost := lostMessages(ctx)
	if len(lost) != 1 {
		t.Fatal("expected a lost message")
	}
	if r, _ := lost[0].Get("lost"); r.Str != "destroyed" {
		t.Fatal("lost reason missing")
	}
	if m, _ := lost[0].Get("message"); m.Str != "driver reset" {
		t.Fatal("lost message missing")
	}
	ls := statesOf(ctx, CanvasLost)
	if len(ls) != 2 || keyOf(ls[0]) != "a" || keyOf(ls[1]) != "b" || ls[0].state.Reason != "the GPU device was lost (destroyed): driver reset" {
		t.Fatalf("unexpected lost canvases %+v", ls)
	}
	if st := statesOf(ctx, CanvasStopped); len(st) != 1 || st[0].state.Message != "second strike" {
		t.Fatalf("a hang seen at the loss should stop, got %+v", st)
	}
	if live.state.held == nil || len(live.state.versions) != 0 || live.state.flights != nil {
		t.Fatal("loss should hold work and forget versions and flights")
	}
	if len(live.surfaces.frames) != 0 {
		t.Fatal("loss should clear presented frames")
	}

	// A replacement resets the engine on the current device and replays held work.
	live.Batch(nil, nil)
	live.EndFrame()
	applied, frames := eng.applied, eng.endFrames
	live.Replaced()
	if ctx.wakes != 2 {
		t.Fatal("Replaced should wake")
	}
	live.Due()
	if eng.resets != 1 || eng.applied != applied+1 || eng.endFrames != frames+1 || live.state.held != nil {
		t.Fatalf("replacement should reset and replay (resets=%d)", eng.resets)
	}

	// A loss without a message names only the reason.
	live.Lost("unknown", "")
	live.Due()
	ls = statesOf(ctx, CanvasLost)
	if ls[len(ls)-1].state.Reason != "the GPU device was lost (unknown)" {
		t.Fatalf("unexpected reason %q", ls[len(ls)-1].state.Reason)
	}
	if m := lostMessages(ctx); len(m) != 2 {
		t.Fatal("second loss should be delivered")
	} else if _, ok := m[1].Get("message"); ok {
		t.Fatal("an empty message should be omitted")
	}

	// A reset failure after a loss is not a new loss for the program, just unavailable.
	eng.resetErr = &GpuError{Kind: GpuErrorClient, Message: "reset failed", Canvases: Stops{All: true}}
	live.Replaced()
	live.Due()
	if len(lostMessages(ctx)) != 2 {
		t.Fatal("a failed reset after a loss should not deliver another loss")
	}
	un := statesOf(ctx, CanvasUnavailable)
	if len(un) != 1 || un[0].state.Reason != "reset failed" || live.state.gpu != nil {
		t.Fatalf("expected unavailable after reset failure, got %+v", un)
	}

	// With nothing held, a replacement does nothing.
	live.Replaced()
	live.Due()
	if len(statesOf(ctx, CanvasUnavailable)) != 1 {
		t.Fatal("replace without held work should do nothing")
	}

	// A loss with no engine is dropped.
	live.Lost("destroyed", "x")
	live.Due()
	if live.loss != nil || len(lostMessages(ctx)) != 2 {
		t.Fatal("a loss without an engine tells nothing")
	}
	_ = mgr

	// Lost does not block on a busy run thread, and works without a context.
	busy, _, _, beng := readyRun(t)
	busy.ctx = nil
	busy.stateMu.Lock()
	busy.Lost("destroyed", "")
	busy.stateMu.Unlock()
	if beng.lostCount != 0 || busy.loss == nil {
		t.Fatal("Lost should queue the loss without blocking")
	}
	busy.Replaced()
	if !busy.replaced.Load() {
		t.Fatal("Replaced should mark without a context")
	}
}

func TestLiveGpuStartOrReset(t *testing.T) {
	// No current device: the generic reason, or the device manager's failure.
	live := New(&fakeContext{}, &ctlDevices{})
	if _, err := live.startOrReset(&runState{}); err == nil || err.Message != "no GPU device could be made" || !err.Canvases.All || err.Kind != GpuErrorClient {
		t.Fatalf("unexpected error %+v", err)
	}
	live = New(&fakeContext{}, &ctlDevices{ready: true, errMsg: "lost adapter"})
	if _, err := live.startOrReset(&runState{}); err == nil || err.Message != "lost adapter" {
		t.Fatalf("unexpected error %+v", err)
	}
	live = New(&fakeContext{}, &ctlDevices{ready: false, errMsg: "ignored"})
	if _, err := live.startOrReset(&runState{}); err == nil || err.Message != "no GPU device could be made" {
		t.Fatalf("a not-ready message should be ignored, got %+v", err)
	}

	// A device without an engine factory, or whose factory fails.
	live = New(&fakeContext{}, &ctlDevices{current: &Dev{}})
	if _, err := live.startOrReset(&runState{}); err == nil || err.Message != errNoEngine.Error() {
		t.Fatalf("unexpected error %+v", err)
	}
	bad := &Dev{Engine: func(string) (GpuEngine, error) { return nil, errors.New("factory failed") }}
	live = New(&fakeContext{}, &ctlDevices{current: bad})
	if _, err := live.startOrReset(&runState{}); err == nil || err.Message != "factory failed" {
		t.Fatalf("unexpected error %+v", err)
	}

	// A fresh engine is started; an existing one is reset.
	eng := newCtlEngine()
	cur := devFor(eng)
	live = New(&fakeContext{}, &ctlDevices{current: cur})
	st := &runState{}
	if dev, err := live.startOrReset(st); err != nil || dev != cur || st.gpu != eng {
		t.Fatal("expected a fresh engine")
	}
	if dev, err := live.startOrReset(st); err != nil || dev != cur || eng.resets != 1 {
		t.Fatal("expected a reset")
	}
	eng.resetErr = &GpuError{Message: "nope"}
	if _, err := live.startOrReset(st); err == nil || err.Message != "nope" {
		t.Fatal("expected the reset failure")
	}
}

func TestLiveGpuReplaceKeepsRestoreAfterLoss(t *testing.T) {
	// Only the first device's failure consumes a pending restore.
	live := New(&fakeContext{}, &ctlDevices{})
	empty := []heldOp{}
	live.state.held = &empty
	live.state.restore = &restoredSnapshot{last: 11}
	live.replace()
	if last, _ := live.Saved(); last != 11 {
		t.Fatal("a failed replacement after a loss should keep the snapshot")
	}

	// The first device failing without a restore tells the program it lost the GPU.
	ctx := &fakeContext{}
	first := New(ctx, &ctlDevices{})
	empty2 := []heldOp{}
	first.state.held, first.state.waiting = &empty2, true
	first.state.restore = &restoredSnapshot{last: 4}
	first.replace()
	if last, _ := first.Saved(); last != 0 || len(lostMessages(ctx)) != 0 {
		t.Fatal("first failure with a restore should consume it without a new loss")
	}

	// Without a context, a failed first device is still unavailable.
	n := New(nil, &ctlDevices{})
	empty3 := []heldOp{}
	n.state.held, n.state.waiting = &empty3, true
	n.replace()
	if n.state.gpu != nil || n.state.held != nil {
		t.Fatal("failed replacement should clear held work")
	}
}

func TestLiveGpuDueSurfaceFailures(t *testing.T) {
	// Surface failures are told as unreported client stops.
	live, ctx, _, _ := readyRun(t)
	live.surfaces.RecordFailure("a", "surface lost")
	live.surfaces.RecordFailure("b", "outdated")
	live.Due()
	st := statesOf(ctx, CanvasStopped)
	if len(st) != 2 || keyOf(st[0]) != "a" || st[0].state.Kind != GpuErrorClient || st[0].state.Report || st[1].state.Message != "outdated" {
		t.Fatalf("unexpected failure stops %+v", st)
	}

	// An idle Due tells nothing.
	live.Due()
	if len(ctx.states) != 2 {
		t.Fatal("idle Due should tell nothing")
	}
}

func TestLiveGpuEndFrame(t *testing.T) {
	t.Cleanup(func() { takeLoseAtFrameEnd() })

	// Active: the engine ends the frame.
	live, _, mgr, eng := readyRun(t)
	live.EndFrame()
	if eng.endFrames != 1 || mgr.polls != 0 {
		t.Fatal("EndFrame should reach the engine")
	}

	// A requested frame-end loss marks the engine lost, destroys the device and polls it.
	GpuLoseDeviceAtFrameEnd(true)
	live.EndFrame()
	if eng.lostCount != 1 || !live.state.dev.destroyed.Load() || mgr.polls != 1 || loseAtFrameEnd.Load() != 0 {
		t.Fatal("frame-end loss should lose the device once")
	}
	live.EndFrame()
	if eng.lostCount != 1 || mgr.polls != 1 {
		t.Fatal("the frame-end loss happens once")
	}

	// A run without an engine leaves the request for a run that has one.
	u := New(&fakeContext{}, &ctlDevices{ready: true, errMsg: "none"})
	u.Input()
	GpuLoseDeviceAtFrameEnd(false)
	u.EndFrame()
	if loseAtFrameEnd.Load() == 0 {
		t.Fatal("a run without an engine should not take the frame-end loss")
	}

	// A held frame end replays, losing the device at its end.
	w, _, wmgr := waitingRun(t)
	w.EndFrame()
	if len(*w.state.held) != 1 || (*w.state.held)[0].kind != heldEndFrame {
		t.Fatal("EndFrame should be held while waiting")
	}
	weng := newCtlEngine()
	makeReady(wmgr, weng)
	w.Replaced()
	w.Due()
	if weng.endFrames != 1 || weng.lostCount != 1 || wmgr.polls != 1 || loseAtFrameEnd.Load() != 0 {
		t.Fatal("held frame end should replay with the frame-end loss")
	}

	// A frame-end loss on an engine without a device marks it lost only.
	GpuLoseDeviceAtFrameEnd(false)
	solo := newCtlEngine()
	live.frameEndLoss(&runState{gpu: solo})
	if solo.lostCount != 1 {
		t.Fatal("engine should be marked lost")
	}
}

func TestLiveGpuInput(t *testing.T) {
	// A device that cannot even report a format is unavailable at once.
	ctx := &fakeContext{}
	live := New(ctx, &ctlDevices{formatErr: errors.New("no adapter")})
	in := live.Input()
	avail, _ := in.Get("available")
	format, _ := in.Get("format")
	if avail.Bool || format.Str != DefaultCanvasFormat {
		t.Fatalf("unexpected input %+v", in)
	}
	if un := statesOf(ctx, CanvasUnavailable); len(un) != 1 || un[0].state.Reason != "no adapter" {
		t.Fatalf("expected unavailable, got %+v", ctx.states)
	}

	// A ready device failing to start is unavailable; a later Input asks again.
	mgr := &ctlDevices{ready: true, getErr: errors.New("busy")}
	sctx := &fakeContext{}
	s := New(sctx, mgr)
	s.Input()
	mgr.getErr = nil
	mgr.dev = devFor(newCtlEngine())
	in = s.Input()
	if a, _ := in.Get("available"); !a.Bool {
		t.Fatal("second Input should start the engine")
	}
	if un := statesOf(sctx, CanvasUnavailable); len(un) != 1 || un[0].state.Reason != "busy" {
		t.Fatalf("expected one unavailable, got %+v", sctx.states)
	}

	// Without a context, an unavailable input tells nobody.
	New(nil, &ctlDevices{ready: true, errMsg: "gone"}).Input()
}
