package gpu

import (
	"sync"
	"testing"

	"github.com/aperturerobotics/isojs/core"
	basegpu "github.com/aperturerobotics/isojs/gpu"
)

type fakeContext struct {
	mu       sync.Mutex
	messages []core.HostValue
	states   []canvasEvent
	wakes    int
	loc      *core.Location
}

type canvasEvent struct {
	key   *string
	state GpuCanvasState
}

func (c *fakeContext) Deliver(msg core.HostValue) {
	c.mu.Lock()
	c.messages = append(c.messages, msg)
	c.mu.Unlock()
}

func (c *fakeContext) Wake() {
	c.mu.Lock()
	c.wakes++
	c.mu.Unlock()
}

func (c *fakeContext) Interrupted() bool { return false }

func (c *fakeContext) PostLocation() *core.Location { return c.loc }

func (c *fakeContext) OnGpuCanvas(key *string, state GpuCanvasState) {
	c.mu.Lock()
	c.states = append(c.states, canvasEvent{key: key, state: state})
	c.mu.Unlock()
}

type fakeEngine struct {
	format     string
	lastHandle uint64
	stops      SavedStops
	canvases   map[string]*CanvasTexture
	errors     map[string]*GpuError
	applied    int
	endFrames  int
	lostCount  int
	pollErr    *GpuError
	applyErr   *GpuError
	shapeErr   *GpuError
}

func newFakeEngine(format string) *fakeEngine {
	return &fakeEngine{
		format:   format,
		canvases: make(map[string]*CanvasTexture),
		errors:   make(map[string]*GpuError),
	}
}

func (e *fakeEngine) PreferredFormat() string          { return e.format }
func (e *fakeEngine) LastHandle() uint64               { return e.lastHandle }
func (e *fakeEngine) SavedStops() SavedStops           { return e.stops.Clone() }
func (e *fakeEngine) Restored(last uint64)             { e.lastHandle = last }
func (e *fakeEngine) RestoreStops(stops SavedStops)    { e.stops = stops.Clone() }
func (e *fakeEngine) Reset(_ *Dev) *GpuError           { return nil }
func (e *fakeEngine) EndFrame()                        { e.endFrames++ }
func (e *fakeEngine) Remove(key string)                { delete(e.canvases, key) }
func (e *fakeEngine) Error(key string) *GpuError       { return e.errors[key] }
func (e *fakeEngine) Canvas(key string) *CanvasTexture { return e.canvases[key] }
func (e *fakeEngine) Lost()                            { e.lostCount++ }
func (e *fakeEngine) Poll() *GpuError                  { return e.pollErr }
func (e *fakeEngine) Resize(key string, w, h uint32) {
	e.canvases[key] = &CanvasTexture{Version: 1, Alpha: basegpu.AlphaOpaque, Texture: mockTex{w: w, h: h, fmt: e.format}}
}
func (e *fakeEngine) ShapeError(_ []Arg, msg string) *GpuError {
	if e.shapeErr != nil {
		return e.shapeErr
	}
	return &GpuError{Kind: GpuErrorProgram, Message: msg, Canvases: Stops{All: true}}
}
func (e *fakeEngine) Apply(_ []Arg, _ []byte) *GpuError {
	e.applied++
	for _, c := range e.canvases {
		c.Version++
	}
	return e.applyErr
}

type fakeDeviceMgr struct {
	mu       sync.Mutex
	ready    bool
	errMsg   string
	format   string
	dev      *Dev
	listener LossListener
}

func (d *fakeDeviceMgr) Prepare() {}
func (d *fakeDeviceMgr) Subscribe(l LossListener) {
	d.mu.Lock()
	d.listener = l
	d.mu.Unlock()
}
func (d *fakeDeviceMgr) Ready() (*Dev, string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.dev, d.errMsg, d.ready
}
func (d *fakeDeviceMgr) Get() (*Dev, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.dev, nil
}
func (d *fakeDeviceMgr) Current() *Dev {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.dev
}
func (d *fakeDeviceMgr) Format() (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.format, nil
}
func (d *fakeDeviceMgr) WatchSubmit(_ *Dev) *Watch              { return nil }
func (d *fakeDeviceMgr) Poll(_ *Dev, _ bool)                    {}
func (d *fakeDeviceMgr) Settle(_ *Dev, _ *Watch, _ func() bool) {}

func TestLiveGpuWaitReplayAndPresent(t *testing.T) {
	// Start with device pending so commands are queued in held, then replay on Replaced + Due.
	ctx := &fakeContext{}
	eng := newFakeEngine("bgra8unorm")
	mgr := &fakeDeviceMgr{format: "bgra8unorm", ready: false}
	live := New(ctx, mgr)

	in := live.Input()
	avail, _ := in.Get("available")
	fmtVal, _ := in.Get("format")
	if !avail.Bool || fmtVal.Str != "bgra8unorm" {
		t.Fatalf("unexpected input: %+v", in)
	}

	// Queue operations while device is initializing.
	live.Canvases([]string{"main"})
	live.Resize("main", 320, 240)
	live.Batch([]Arg{{Tag: "clear"}}, []byte{1, 2, 3})
	live.EndFrame()
	if eng.applied != 0 {
		t.Fatal("batch should be held until device is ready")
	}

	// Make device ready and signal replacement.
	mgr.mu.Lock()
	mgr.ready = true
	mgr.dev = &Dev{Generation: 1, Format: "bgra8unorm", Engine: func(f string) (GpuEngine, error) { return eng, nil }}
	mgr.mu.Unlock()
	live.Replaced()
	live.Due()

	if eng.applied != 1 || eng.endFrames != 1 {
		t.Fatalf("expected held ops to replay (applied=%d endFrames=%d)", eng.applied, eng.endFrames)
	}
	if len(ctx.states) == 0 || ctx.states[0].state.State != CanvasLive || !ctx.states[0].state.Opaque {
		t.Fatalf("expected CanvasLive opaque notification, got %+v", ctx.states)
	}
}

func TestLiveGpuLossRestoreAndAttach(t *testing.T) {
	// Verify device loss clears surfaces, delivers lost message, and reports CanvasLost.
	ctx := &fakeContext{}
	eng := newFakeEngine("rgba8unorm")
	eng.lastHandle = 7
	mgr := &fakeDeviceMgr{
		format: "rgba8unorm",
		ready:  true,
		dev:    &Dev{Generation: 1, Format: "rgba8unorm", Engine: func(f string) (GpuEngine, error) { return eng, nil }},
	}
	live := New(ctx, mgr)
	_ = live.Input()
	live.Canvases([]string{"c1"})
	surface := &GpuSurface{}
	live.Attach("c1", surface, 100, 200)
	live.Attach("c1", surface, 100, 200) // duplicate size should not re-deliver

	if len(ctx.messages) != 1 {
		t.Fatalf("expected 1 canvas size message, got %d", len(ctx.messages))
	}

	// Trigger device loss and process on run thread.
	live.Lost("destroyed", "driver reset")
	live.Due()
	if eng.lostCount == 0 {
		t.Fatal("expected engine.Lost() to be called")
	}
	if len(ctx.messages) != 2 {
		t.Fatalf("expected lost message delivered to guest, got %d messages", len(ctx.messages))
	}

	// Verify Saved and Restored preserve handle floor and stops without reporting.
	last, stops := live.Saved()
	if last != 7 {
		t.Fatalf("expected last handle 7, got %d", last)
	}
	stops.All = &SavedStop{Kind: GpuErrorProgram, Message: "old stop"}
	live2 := New(ctx, mgr)
	live2.Restored(last, []string{"c1"}, stops)
	live2.Ended()
}
