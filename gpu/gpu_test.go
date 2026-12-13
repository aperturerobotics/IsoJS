package gpu

import (
	"slices"
	"strings"
	"testing"
	"time"
)

type mockTex struct {
	w, h uint32
	f    TextureFormat
}

func (t mockTex) Width() uint32         { return t.w }
func (t mockTex) Height() uint32        { return t.h }
func (t mockTex) Format() TextureFormat { return t.f }

type mockDevice struct {
	limits    Limits
	pollPanic string
}

func (d *mockDevice) Limits() Limits { return d.limits }
func (d *mockDevice) Poll() error {
	if d.pollPanic != "" {
		panic(d.pollPanic)
	}
	return nil
}
func (d *mockDevice) CreateTexture(desc TextureDescriptor) Texture {
	return mockTex{w: desc.Width, h: desc.Height, f: desc.Format}
}

type mockQueue struct {
	callbacks []func()
}

func (q *mockQueue) OnSubmittedWorkDone(cb func()) {
	q.callbacks = append(q.callbacks, cb)
}

func (q *mockQueue) finishAll() {
	cbs := q.callbacks
	q.callbacks = nil
	for _, cb := range cbs {
		cb()
	}
}

func TestClampSizeAndPreferredFormat(t *testing.T) {
	// Verify aspect-preserving clamping above 4096 and backend format selection.
	if w, h := ClampSize(800, 600); w != 800 || h != 600 {
		t.Fatalf("ClampSize(800, 600) = (%d, %d)", w, h)
	}
	if w, h := ClampSize(8192, 4096); w != 4096 || h != 2048 {
		t.Fatalf("ClampSize(8192, 4096) = (%d, %d), want (4096, 2048)", w, h)
	}
	if w, h := ClampSize(100000, 1); w != 4096 || h != 1 {
		t.Fatalf("ClampSize(100000, 1) = (%d, %d), want (4096, 1)", w, h)
	}
	if PreferredFormat(BackendMetal) != FormatBgra8Unorm || PreferredFormat(BackendVulkan) != FormatRgba8Unorm {
		t.Fatal("PreferredFormat mismatch")
	}
}

func TestPollRecoversLostDevicePanic(t *testing.T) {
	// Device::poll panic returns false; unrelated panic must propagate.
	okDev := &mockDevice{limits: DeviceLimits()}
	if !Poll(okDev) {
		t.Fatal("expected Poll to return true on healthy device")
	}
	lostDev := &mockDevice{limits: DeviceLimits(), pollPanic: "Error in Device::poll: Parent device is lost"}
	if Poll(lostDev) {
		t.Fatal("expected Poll to return false on lost-device panic")
	}
	defer func() {
		if r := recover(); r != "other panic" {
			t.Fatalf("expected 'other panic' to propagate, got %v", r)
		}
	}()
	otherDev := &mockDevice{limits: DeviceLimits(), pollPanic: "other panic"}
	Poll(otherDev)
}

func TestGpuCanvasMemoryResetAndStops(t *testing.T) {
	// Create Gpu, configure a canvas, allocate buffer, render, and verify reset & snapshot stops.
	dev := &mockDevice{limits: DeviceLimits()}
	q := &mockQueue{}
	g, err := New(dev, q, FormatBgra8Unorm)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	if g.PreferredFormat() != "bgra8unorm" {
		t.Fatalf("PreferredFormat = %q", g.PreferredFormat())
	}
	g.Resize("main", 320, 240)

	// Apply a batch that creates a buffer, configures the canvas, and renders a pass.
	ops := []Arg{
		{Kind: ArgMap, M: map[string]Arg{"op": {Kind: ArgStr, S: "createBuffer"}, "handle": {Kind: ArgNum, N: 1}, "size": {Kind: ArgNum, N: 1024}}},
		{Kind: ArgMap, M: map[string]Arg{"op": {Kind: ArgStr, S: "context"}, "handle": {Kind: ArgNum, N: 2}, "key": {Kind: ArgStr, S: "main"}, "alphaMode": {Kind: ArgStr, S: "premultiplied"}}},
		{Kind: ArgMap, M: map[string]Arg{"op": {Kind: ArgStr, S: "renderPass"}, "key": {Kind: ArgStr, S: "main"}}},
	}
	if err := g.Apply(ops, nil); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if g.Memory() != 1024 || g.LastHandle() != 2 {
		t.Fatalf("memory=%d lastHandle=%d", g.Memory(), g.LastHandle())
	}
	c, ok := g.Canvas("main")
	if !ok || c.Version != 1 || c.Alpha != AlphaPremultiplied {
		t.Fatalf("Canvas = %+v, %v", c, ok)
	}

	// Verify two device-loss strikes within StrikeWindow stop all canvases on next Poll.
	q.finishAll()
	now := time.Now()
	g.WorkFinished()
	g.WorkInFlight()
	g.LostAt(now)
	if err := g.Reset(dev, q); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}

	// Trigger second strike within StrikeWindow and verify Poll reports HangMessage.
	g.WorkFinished()
	g.WorkInFlight()
	g.LostAt(now.Add(5 * time.Second))
	if err := g.Poll(); err == nil || err.Error() != HangMessage {
		t.Fatalf("expected HangMessage on second strike, got %v", err)
	}

	// Verify SavedStops / RestoreStops round-trip into a fresh Gpu.
	saved := g.SavedStops()
	g2, _ := New(dev, q, FormatBgra8Unorm)
	g2.Restored(g.LastHandle())
	g2.RestoreStops(saved)
	if g2.Error("main") == nil || g2.Error("main").Message != HangMessage {
		t.Fatalf("restored error = %v", g2.Error("main"))
	}
}

func opArg(fields map[string]Arg) Arg { return Arg{Kind: ArgMap, M: fields} }

func strArg(s string) Arg { return Arg{Kind: ArgStr, S: s} }

func numArg(n float64) Arg { return Arg{Kind: ArgNum, N: n} }

func renderOp(key string) Arg {
	return opArg(map[string]Arg{"op": strArg("renderPass"), "key": strArg(key)})
}

func contextOp(key string, handle float64) Arg {
	return opArg(map[string]Arg{"op": strArg("context"), "key": strArg(key), "handle": numArg(handle)})
}

func submitOp() Arg { return opArg(map[string]Arg{"op": strArg("submit")}) }

func newTestGpu(t *testing.T) (*Gpu, *mockDevice, *mockQueue) {
	t.Helper()
	dev := &mockDevice{limits: DeviceLimits()}
	q := &mockQueue{}
	g, err := New(dev, q, FormatRgba8Unorm)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	return g, dev, q
}

// backdate makes every tracked submission look older than the hang threshold.
func backdate(g *Gpu, by time.Duration) {
	for _, tr := range g.submits {
		tr.submit.submittedAt = tr.submit.submittedAt.Add(-by)
	}
}

func TestNewRejectsBadDevice(t *testing.T) {
	if _, err := New(&mockDevice{limits: DeviceLimits()}, nil, FormatOther); err == nil || !strings.Contains(err.Error(), "Other is not a canvas format") {
		t.Fatalf("FormatOther error = %v", err)
	}
	_, err := New(&mockDevice{}, nil, FormatBgra8Unorm)
	ge, ok := err.(*GpuError)
	if !ok || ge.Kind != ErrorClient || !ge.Canvases.All {
		t.Fatalf("low limits error = %#v", err)
	}
	for _, name := range []string{"max_texture_dimension_2d", "max_buffer_size", "max_bind_groups", "max_bindings_per_bind_group"} {
		if !strings.Contains(ge.Message, name) {
			t.Errorf("message %q missing %s", ge.Message, name)
		}
	}
}

func TestGpuAccessors(t *testing.T) {
	g, dev, q := newTestGpu(t)
	if g.Device() != dev || g.Queue() != q {
		t.Fatal("Device/Queue do not return the constructor arguments")
	}
	if g.PreferredFormat() != "rgba8unorm" {
		t.Fatalf("PreferredFormat = %q", g.PreferredFormat())
	}
	if g.Memory() != 0 || g.LastHandle() != 0 || g.Error("any") != nil {
		t.Fatal("fresh Gpu should have no memory, handles, or errors")
	}

	// Buffers are counted until destroyed; unknown destroys are ignored.
	ops := []Arg{
		opArg(map[string]Arg{"op": strArg("createBuffer"), "handle": numArg(3), "size": numArg(100)}),
		opArg(map[string]Arg{"op": strArg("createBuffer"), "handle": numArg(5), "size": numArg(28)}),
		opArg(map[string]Arg{"op": strArg("destroy"), "handle": numArg(3)}),
		opArg(map[string]Arg{"op": strArg("destroy"), "handle": numArg(99)}),
	}
	if err := g.Apply(ops, nil); err != nil {
		t.Fatal(err)
	}
	if g.Memory() != 28 || g.LastHandle() != 99 {
		t.Fatalf("Memory=%d LastHandle=%d, want 28, 99", g.Memory(), g.LastHandle())
	}

	// Restored never lowers the last handle but always marks it stale.
	g.Restored(10)
	if g.LastHandle() != 99 || g.staleUpTo != 99 {
		t.Fatalf("Restored(10): last=%d stale=%d", g.LastHandle(), g.staleUpTo)
	}
	g.Restored(200)
	if g.LastHandle() != 200 || g.staleUpTo != 200 {
		t.Fatalf("Restored(200): last=%d stale=%d", g.LastHandle(), g.staleUpTo)
	}
}

func TestGpuEndFrameAndRemove(t *testing.T) {
	g, _, _ := newTestGpu(t)
	g.Resize("a", 64, 32)
	if err := g.Apply([]Arg{contextOp("a", 1), renderOp("a")}, nil); err != nil {
		t.Fatal(err)
	}
	tgt := g.findTarget("a")
	if tgt.fresh {
		t.Fatal("rendered canvas should not be fresh before EndFrame")
	}
	g.EndFrame()
	if !tgt.fresh {
		t.Fatal("EndFrame should mark canvases fresh")
	}

	// Removing an unknown key is a no-op; removing a known key clears its size.
	g.Remove("missing")
	g.Remove("a")
	if tgt.present || tgt.width != 0 || tgt.height != 0 {
		t.Fatalf("Remove left target %+v", tgt)
	}
	// A removed canvas can no longer be configured.
	err := g.Apply([]Arg{contextOp("a", 2)}, nil)
	if err == nil || !strings.Contains(err.Error(), "unknown canvas") {
		t.Fatalf("context on removed canvas = %v", err)
	}
}

func TestGpuShapeError(t *testing.T) {
	g, _, _ := newTestGpu(t)
	g.Resize("a", 1, 1)
	g.Resize("b", 1, 1)

	// Only canvases rendered by the batch are stopped, deduplicated and sorted.
	err := g.ShapeError([]Arg{renderOp("b"), renderOp("a"), renderOp("b"), submitOp()}, "bad shape")
	ge, ok := err.(*GpuError)
	if !ok || ge.Kind != ErrorProgram || ge.Message != "bad shape" || !slices.Equal(ge.Canvases.Canvases, []string{"a", "b"}) {
		t.Fatalf("ShapeError = %#v", err)
	}
	if g.Error("a") != ge || g.Error("b") != ge || g.Error("c") != nil {
		t.Fatal("Error should return the per-canvas stop")
	}

	// Re-stopping already stopped canvases reports nothing new.
	if err := g.ShapeError([]Arg{renderOp("a")}, "again"); err != nil {
		t.Fatalf("repeat ShapeError = %v", err)
	}

	// Without ops the whole run stops; every canvas present is already stopped,
	// so no fresh error is reported but the run-wide error is recorded.
	if err := g.ShapeError(nil, "all"); err != nil {
		t.Fatalf("ShapeError(nil) with all canvases stopped = %v", err)
	}
	if g.Error("c") == nil || g.Error("c").Message != "all" || !g.Error("c").Canvases.All {
		t.Fatalf("run-wide Error = %#v", g.Error("c"))
	}
	if g.Error("a").Message != "bad shape" {
		t.Fatal("per-canvas stop should take precedence over run-wide stop")
	}

	// Once everything is stopped, ShapeError and Apply are ignored.
	if err := g.ShapeError(nil, "ignored"); err != nil {
		t.Fatalf("ShapeError after all stopped = %v", err)
	}
	if err := g.Apply([]Arg{submitOp()}, nil); err != nil || len(g.submits) != 0 {
		t.Fatalf("Apply after all stopped = %v, submits=%d", err, len(g.submits))
	}
}

func TestGpuShapeErrorWithoutOpsStopsAll(t *testing.T) {
	g, _, _ := newTestGpu(t)
	g.Resize("a", 1, 1)
	err := g.ShapeError(nil, "boom")
	ge, ok := err.(*GpuError)
	if !ok || !ge.Canvases.All || ge.Kind != ErrorProgram {
		t.Fatalf("ShapeError(nil) = %#v", err)
	}
}

func TestGpuPollCompletedWork(t *testing.T) {
	g, _, q := newTestGpu(t)
	if err := g.Poll(); err != nil {
		t.Fatalf("Poll without submits = %v", err)
	}
	if err := g.Apply([]Arg{submitOp()}, nil); err != nil {
		t.Fatal(err)
	}
	if len(g.submits) != 1 || len(q.callbacks) != 1 {
		t.Fatalf("submits=%d callbacks=%d", len(g.submits), len(q.callbacks))
	}

	// Finished work is pruned and counts as finished for strike accounting,
	// even if it would otherwise exceed the hang threshold.
	q.finishAll()
	backdate(g, 2*Hang)
	if err := g.Poll(); err != nil {
		t.Fatalf("Poll after completion = %v", err)
	}
	if len(g.submits) != 0 || !g.strikes.sawFinished {
		t.Fatalf("submits=%d sawFinished=%v", len(g.submits), g.strikes.sawFinished)
	}
}

func TestGpuPollDetectsHungCanvas(t *testing.T) {
	g, _, _ := newTestGpu(t)
	g.Resize("a", 8, 8)
	g.Resize("b", 8, 8)
	if err := g.Apply([]Arg{contextOp("a", 1), renderOp("a")}, nil); err != nil {
		t.Fatal(err)
	}

	// Unfinished work younger than the threshold is not hung yet.
	if err := g.judgeHangs(g.submits[0].submit.submittedAt.Add(Hang/2), Hang); err != nil {
		t.Fatalf("judgeHangs on fresh submit = %v", err)
	}
	if g.submits[0].submit.isHung() {
		t.Fatal("fresh submit should not be hung")
	}

	backdate(g, 2*Hang)
	err := g.Poll()
	ge, ok := err.(*GpuError)
	if !ok || ge.Kind != ErrorClient || ge.Message != HangMessage || !slices.Equal(ge.Canvases.Canvases, []string{"a"}) {
		t.Fatalf("hung Poll = %#v", err)
	}
	if !g.submits[0].submit.isHung() || !g.submits[0].reported {
		t.Fatal("hung submit should be flagged and reported")
	}
	if g.Error("b") != nil {
		t.Fatal("unrelated canvas should keep running")
	}

	// A hang is reported once; the unfinished submit stays tracked.
	if err := g.Poll(); err != nil {
		t.Fatalf("second Poll = %v", err)
	}
	if len(g.submits) != 1 {
		t.Fatalf("submits=%d, want 1", len(g.submits))
	}
}

func TestJudgeHangsWithoutCanvasStopsAll(t *testing.T) {
	g, _, q := newTestGpu(t)
	g.Resize("a", 8, 8)
	if err := g.Apply([]Arg{submitOp()}, nil); err != nil {
		t.Fatal(err)
	}
	if err := g.Apply([]Arg{submitOp()}, nil); err != nil {
		t.Fatal(err)
	}
	// Complete only the first submit.
	q.callbacks[0]()

	start := g.submits[1].submit.submittedAt
	if err := g.judgeHangs(start.Add(Hang-time.Millisecond), Hang); err != nil {
		t.Fatalf("judgeHangs before threshold = %v", err)
	}
	if len(g.submits) != 1 {
		t.Fatalf("completed submit not pruned: %d", len(g.submits))
	}
	err := g.judgeHangs(start.Add(Hang), Hang)
	ge, ok := err.(*GpuError)
	if !ok || !ge.Canvases.All || ge.Message != HangMessage {
		t.Fatalf("judgeHangs at threshold = %#v", err)
	}
}

func TestSubmitJudge(t *testing.T) {
	now := time.Now()
	s := &Submit{submittedAt: now}
	s.judge(now.Add(Hang/2), Hang)
	if s.isHung() {
		t.Fatal("submit hung before threshold")
	}
	s.judge(now.Add(Hang), Hang)
	if !s.isHung() {
		t.Fatal("submit not hung at threshold")
	}

	done := &Submit{submittedAt: now}
	done.done.Store(true)
	done.judge(now.Add(10*Hang), Hang)
	if done.isHung() {
		t.Fatal("completed submit must never be hung")
	}

	// Completion callbacks are ignored once a submit is forgotten.
	q := &mockQueue{}
	f := newSubmit(q)
	f.forget()
	q.finishAll()
	if f.isDone() {
		t.Fatal("forgotten submit should ignore completion")
	}
	if newSubmit(nil) == nil {
		t.Fatal("newSubmit(nil) should still return a submit")
	}
}

func TestStrikes(t *testing.T) {
	now := time.Now()
	var s Strikes
	if s.strike(now) {
		t.Fatal("first strike should not stop")
	}
	// Consecutive losses with no finished work in between count as one.
	if s.strike(now.Add(time.Second)) {
		t.Fatal("strike without finished work should not stop")
	}
	s.finished()
	if !s.strike(now.Add(2 * time.Second)) {
		t.Fatal("second strike within window should stop")
	}
	s.finished()
	if s.strike(now.Add(2*time.Second + StrikeWindow + time.Second)) {
		t.Fatal("strike outside window should restart the window")
	}
}

func TestGpuPollDeviceLoss(t *testing.T) {
	g, dev, _ := newTestGpu(t)
	g.Resize("a", 8, 8)
	if err := g.Apply([]Arg{submitOp()}, nil); err != nil {
		t.Fatal(err)
	}
	dev.pollPanic = "Error in Device::poll: lost"

	// First loss with work in flight is a single strike: no error yet.
	if err := g.Poll(); err != nil {
		t.Fatalf("first loss Poll = %v", err)
	}
	if !g.lost || len(g.submits) != 0 || !g.strikes.hasStrike {
		t.Fatalf("lost=%v submits=%d hasStrike=%v", g.lost, len(g.submits), g.strikes.hasStrike)
	}
	// While lost, Poll is a no-op even with new submissions.
	if err := g.Apply([]Arg{submitOp()}, nil); err != nil {
		t.Fatal(err)
	}
	if err := g.Poll(); err != nil {
		t.Fatalf("Poll while lost = %v", err)
	}

	// Recover, finish some work, then lose the device again with work in flight.
	healthy := &mockDevice{limits: DeviceLimits()}
	q2 := &mockQueue{}
	if err := g.Reset(healthy, q2); err != nil {
		t.Fatal(err)
	}
	if g.Device() != healthy || g.Queue() != q2 || g.lost {
		t.Fatal("Reset did not install the new device")
	}
	g.WorkFinished()
	if err := g.Apply([]Arg{submitOp()}, nil); err != nil {
		t.Fatal(err)
	}
	healthy.pollPanic = "Error in Device::poll: lost again"
	err := g.Poll()
	ge, ok := err.(*GpuError)
	if !ok || ge.Message != HangMessage || !ge.Canvases.All || ge.Kind != ErrorClient {
		t.Fatalf("second strike Poll = %#v", err)
	}
	if g.Error("a") != ge {
		t.Fatal("second strike should stop all canvases")
	}
	// The queued hang error is delivered only once.
	if err := g.Poll(); err != nil {
		t.Fatalf("Poll after strike-out = %v", err)
	}
}

func TestGpuResetClearsResources(t *testing.T) {
	g, dev, q := newTestGpu(t)
	g.Resize("a", 16, 16)
	ops := []Arg{
		opArg(map[string]Arg{"op": strArg("createBuffer"), "handle": numArg(1), "size": numArg(64)}),
		contextOp("a", 2),
		renderOp("a"),
	}
	if err := g.Apply(ops, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := g.Canvas("a"); !ok {
		t.Fatal("canvas should be drawn")
	}

	// A replacement device that is too weak is rejected without changing state.
	if err := g.Reset(&mockDevice{}, q); err == nil {
		t.Fatal("Reset with low limits should fail")
	}
	if g.Device() != dev || g.Memory() != 64 {
		t.Fatal("failed Reset must not modify state")
	}

	if err := g.Reset(dev, q); err != nil {
		t.Fatal(err)
	}
	if g.Memory() != 0 || len(g.handleSizes) != 0 || len(g.contextHandles) != 0 {
		t.Fatal("Reset should clear tracked resources")
	}
	if _, ok := g.Canvas("a"); ok {
		t.Fatal("Reset should drop canvas textures")
	}
	tgt := g.findTarget("a")
	if !tgt.present || tgt.width != 16 || tgt.height != 16 {
		t.Fatalf("Reset should preserve canvas sizes: %+v", tgt)
	}

	// Batches referencing pre-loss handles are dropped quietly.
	stale := opArg(map[string]Arg{"op": strArg("submit"), "ref": numArg(2)})
	if err := g.Apply([]Arg{stale}, nil); err != nil || len(g.submits) != 0 {
		t.Fatalf("stale batch: err=%v submits=%d", err, len(g.submits))
	}
}

func TestSavedStopsRoundTrip(t *testing.T) {
	g, _, _ := newTestGpu(t)
	if s := g.SavedStops(); s.All != nil || len(s.Canvases) != 0 {
		t.Fatalf("empty SavedStops = %+v", s)
	}

	g.Resize("z", 1, 1)
	g.Resize("m", 1, 1)
	g.Resize("a", 1, 1)
	if err := g.ShapeError([]Arg{renderOp("z"), renderOp("a")}, "first"); err == nil {
		t.Fatal("expected per-canvas stop")
	}
	if err := g.ShapeError([]Arg{renderOp("m")}, "second"); err == nil {
		t.Fatal("expected per-canvas stop")
	}

	perCanvas := g.SavedStops()
	want := []SavedCanvasStop{
		{Key: "a", Stop: SavedStop{Kind: ErrorProgram, Message: "first"}},
		{Key: "m", Stop: SavedStop{Kind: ErrorProgram, Message: "second"}},
		{Key: "z", Stop: SavedStop{Kind: ErrorProgram, Message: "first"}},
	}
	if perCanvas.All != nil || !slices.Equal(perCanvas.Canvases, want) {
		t.Fatalf("per-canvas SavedStops = %+v", perCanvas)
	}

	g2, _, _ := newTestGpu(t)
	g2.RestoreStops(perCanvas)
	if g2.all != nil {
		t.Fatal("per-canvas restore should not stop the whole run")
	}
	for _, w := range want {
		e := g2.Error(w.Key)
		if e == nil || e.Message != w.Stop.Message || e.Kind != w.Stop.Kind || !slices.Equal(e.Canvases.Canvases, []string{w.Key}) {
			t.Fatalf("restored %s = %#v", w.Key, e)
		}
	}
	if g2.Error("other") != nil {
		t.Fatal("unrelated canvas should not be stopped")
	}

	// Stopping everything adds a run-wide entry alongside the per-canvas ones.
	g.Resize("fresh", 1, 1)
	if err := g.ShapeError(nil, "everything"); err == nil {
		t.Fatal("expected run-wide stop with a fresh canvas present")
	}
	all := g.SavedStops()
	if all.All == nil || *all.All != (SavedStop{Kind: ErrorProgram, Message: "everything"}) || len(all.Canvases) != 3 {
		t.Fatalf("all-stopped SavedStops = %+v", all)
	}

	g3, _, _ := newTestGpu(t)
	g3.RestoreStops(SavedStops{All: all.All})
	if e := g3.Error("anything"); e == nil || !e.Canvases.All || e.Message != "everything" {
		t.Fatalf("restored run-wide error = %#v", e)
	}
	// Restored run-wide stops suppress new work.
	if err := g3.Apply([]Arg{submitOp()}, nil); err != nil || len(g3.submits) != 0 {
		t.Fatal("Apply should be ignored after restoring a run-wide stop")
	}
}

func TestTextureFormatStringAndMixedStopBatch(t *testing.T) {
	// Verify all TextureFormat.String() variants.
	if FormatBgra8Unorm.String() != "Bgra8Unorm" || FormatRgba8Unorm.String() != "Rgba8Unorm" || FormatOther.String() != "Other" {
		t.Fatalf("unexpected TextureFormat strings: %q, %q, %q", FormatBgra8Unorm.String(), FormatRgba8Unorm.String(), FormatOther.String())
	}

	// Verify a batch targeting one stopped and one active canvas still runs for the active canvas.
	g, _, _ := newTestGpu(t)
	g.Resize("a", 0, 10)
	g.Resize("b", 16, 16)
	if err := g.Apply([]Arg{contextOp("a", 1), renderOp("a")}, nil); err != nil {
		t.Fatalf("zero-width render should not error: %v", err)
	}
	if _, ok := g.Canvas("a"); ok {
		t.Fatal("zero-width canvas should not allocate a texture")
	}
	if err := g.ShapeError([]Arg{renderOp("a")}, "bad a"); err == nil {
		t.Fatal("expected ShapeError for canvas a")
	}
	if err := g.Apply([]Arg{contextOp("b", 2), renderOp("a"), renderOp("b")}, nil); err != nil {
		t.Fatalf("mixed batch with one active canvas failed: %v", err)
	}
	if _, ok := g.Canvas("b"); !ok {
		t.Fatal("active canvas b should have rendered")
	}

	// Verify missing op name stops the batch cleanly.
	if err := g.Apply([]Arg{{}}, nil); err == nil {
		t.Fatal("expected error for op missing name")
	}
}
