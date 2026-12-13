package mobile

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/core"
	"github.com/aperturerobotics/isojs/mobile/gpu"
)

// postsHandler records what a live run hands the app.
type postsHandler struct {
	mu      sync.Mutex
	bytes   []string
	exit    LiveExit
	exitErr *IsoJSError
	exited  chan struct{}
}

func newPostsHandler() *postsHandler {
	return &postsHandler{exited: make(chan struct{})}
}

func (h *postsHandler) OnPosts(string) {}

func (h *postsHandler) OnPostsBytes(post []byte) {
	h.mu.Lock()
	h.bytes = append(h.bytes, string(post))
	h.mu.Unlock()
}

func (h *postsHandler) OnExit(exit LiveExit, err *IsoJSError) {
	h.mu.Lock()
	h.exit, h.exitErr = exit, err
	h.mu.Unlock()
	close(h.exited)
}

// livePosts is an encoder's posts that records how the run used them.
type livePosts struct {
	testPosts
	mu        sync.Mutex
	ctx       LiveContext
	delivered []core.HostValue
	ended     bool
	surfaces  *recordedSurfaces
}

func (p *livePosts) Delivered(message core.HostValue) {
	p.mu.Lock()
	p.delivered = append(p.delivered, message)
	p.mu.Unlock()
}

func (p *livePosts) Input(input core.HostValue) core.HostValue {
	return core.ObjectValue(core.HostField{Key: "wrapped", Value: input})
}

func (p *livePosts) Release() [][]byte {
	return [][]byte{[]byte("held-1"), []byte("held-2")}
}

func (p *livePosts) Surfaces() LiveSurfaces {
	if p.surfaces == nil {
		return nil
	}
	return p.surfaces
}

func (p *livePosts) Ended() {
	p.mu.Lock()
	p.ended = true
	p.mu.Unlock()
}

// recordedSurfaces records the surfaces attached and detached.
type recordedSurfaces struct {
	mu       sync.Mutex
	attached map[string][2]uint32
	detached []string
}

func (s *recordedSurfaces) Attach(key string, _ *gpu.GpuSurface, width, height uint32) {
	s.mu.Lock()
	s.attached[key] = [2]uint32{width, height}
	s.mu.Unlock()
}

func (s *recordedSurfaces) Detach(key string) {
	s.mu.Lock()
	s.detached = append(s.detached, key)
	s.mu.Unlock()
}

// blockingEngine runs each program until release closes, reading its input first.
func blockingEngine(release <-chan struct{}, input chan<- core.HostValue) *stubEngine {
	return &stubEngine{
		execFn: func(_ core.Compiled, cfg core.ExecuteConfig) core.Outcome {
			inputFn, _ := findGlobal(cfg.Globals, "__input")
			val, _ := inputFn.CallFn(nil, &core.CallContext{})
			if input != nil {
				input <- val
			}
			<-release
			return core.Outcome{Data: core.Data{Value: val}}
		},
	}
}

func TestLiveRunDeliverUntilEnded(t *testing.T) {
	release := make(chan struct{})
	withStubEngine(t, blockingEngine(release, nil))
	prog, err := NewProgram("return __input();", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}
	handler := newPostsHandler()
	live, err := prog.StartLive("{}", handler, LiveOptions{}, nil, nil)
	if err != nil {
		t.Fatalf("StartLive failed: %v", err)
	}

	// Messages are taken while the run lives; a message that isn't JSON is refused.
	if err := live.Deliver("{\"a\":1}"); err != nil {
		t.Fatalf("Deliver failed: %v", err)
	}
	var psErr *IsoJSError
	if err := live.Deliver("{bad"); !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidInput {
		t.Fatalf("expected InvalidInput, got %v", err)
	}
	frames := AdoptLiveFrames(live)
	if frames.Send(Frame{T: 1}) != 0 {
		t.Fatal("Send failed while the run lives")
	}

	// The inbox holds liveInboxSize messages, then refuses more.
	for i := 2; i < liveInboxSize; i++ {
		if err := live.DeliverValue(core.NumberValue(float64(i))); err != nil {
			t.Fatalf("DeliverValue %d failed: %v", i, err)
		}
	}
	if err := live.DeliverValue(core.Null()); !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidState {
		t.Fatalf("expected a full inbox, got %v", err)
	}

	// Once the run ends, nothing more is taken.
	close(release)
	live.Wait()
	<-handler.exited
	if handler.exit != LiveExitCompleted || live.IsRunning() {
		t.Fatalf("exit = %v, running = %v", handler.exit, live.IsRunning())
	}
	if err := live.DeliverValue(core.Null()); !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidState {
		t.Fatalf("expected InvalidState after the end, got %v", err)
	}
	if frames.Send(Frame{T: 2}) != 1 {
		t.Fatal("Send succeeded after the end")
	}
	frames.Close()
	if frames.Send(Frame{T: 3}) != 1 {
		t.Fatal("Send succeeded after Close")
	}
}

func TestLiveRunEncoderPosts(t *testing.T) {
	release := make(chan struct{})
	input := make(chan core.HostValue, 1)
	withStubEngine(t, blockingEngine(release, input))
	prog, _ := NewProgram("return __input();", "__input")
	posts := &livePosts{surfaces: &recordedSurfaces{attached: map[string][2]uint32{}}}
	enc := NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		liveFn: func(ctx LiveContext) EncodePosts {
			posts.ctx = ctx
			return posts
		},
	})
	handler := newPostsHandler()
	live, err := prog.StartLive("{\"n\":1}", handler, LiveOptions{}, nil, enc)
	if err != nil {
		t.Fatalf("StartLive failed: %v", err)
	}

	// The program reads the input as the posts give it.
	got := <-input
	if got.Kind != core.KindObject || got.Object[0].Key != "wrapped" {
		t.Fatalf("input = %+v", got)
	}

	// Surfaces go to the encoder's surfaces.
	if !live.AttachSurface("main", &gpu.GpuSurface{}, 640, 480) || !live.DetachSurface("main") {
		t.Fatal("expected the encoder to take surfaces")
	}
	if posts.surfaces.attached["main"] != [2]uint32{640, 480} || len(posts.surfaces.detached) != 1 {
		t.Fatalf("surfaces = %+v", posts.surfaces)
	}

	// The posts' context delivers to its run and tells of delivered messages.
	if !posts.ctx.Deliver(core.StringValue("self")) || posts.ctx.Interrupted() {
		t.Fatal("the context could not deliver to its live run")
	}
	_ = live.Deliver("2")
	posts.mu.Lock()
	delivered := len(posts.delivered)
	posts.mu.Unlock()
	if delivered != 2 {
		t.Fatalf("delivered = %d, want 2", delivered)
	}

	// As the run ends, the posts held back reach the app and the posts end.
	close(release)
	live.Wait()
	<-handler.exited
	if len(handler.bytes) != 2 || handler.bytes[0] != "held-1" || !posts.ended {
		t.Fatalf("posts = %q, ended = %v", handler.bytes, posts.ended)
	}
	if posts.ctx.Deliver(core.Null()) {
		t.Fatal("the context delivered to an ended run")
	}
}

func TestLiveRunStopKeepsHeldPosts(t *testing.T) {
	release := make(chan struct{})
	withStubEngine(t, blockingEngine(release, nil))
	prog, _ := NewProgram("return __input();", "__input")
	posts := &livePosts{}
	enc := NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		liveFn: func(ctx LiveContext) EncodePosts {
			posts.ctx = ctx
			return posts
		},
	})
	handler := newPostsHandler()
	live, err := prog.StartLive("{}", handler, LiveOptions{}, nil, enc)
	if err != nil {
		t.Fatalf("StartLive failed: %v", err)
	}

	// An encoder without surfaces takes none.
	if live.AttachSurface("main", &gpu.GpuSurface{}, 1, 1) || live.DetachSurface("main") {
		t.Fatal("expected no surfaces")
	}

	// Stopping the run ends the posts without handing over what they hold.
	go func() {
		for !live.Interrupted() {
			runtime.Gosched()
		}
		close(release)
	}()
	live.Stop()
	<-handler.exited
	if handler.exit != LiveExitInterrupted || len(handler.bytes) != 0 || !posts.ended {
		t.Fatalf("exit = %v, posts = %q, ended = %v", handler.exit, handler.bytes, posts.ended)
	}
	if !posts.ctx.Interrupted() {
		t.Fatal("the context did not see the interruption")
	}
}

func TestLiveRunFailedAndPaused(t *testing.T) {
	withStubEngine(t, &stubEngine{
		execFn: func(core.Compiled, core.ExecuteConfig) core.Outcome {
			return core.Outcome{Diagnostic: &core.Diagnostic{Kind: core.DiagnosticRuntime, RuntimeKind: "TypeError", Message: "boom"}}
		},
	})
	prog, _ := NewProgram("boom", "__input")
	handler := newPostsHandler()
	live, err := prog.StartLive("{}", handler, LiveOptions{}, nil, nil)
	if err != nil {
		t.Fatalf("StartLive failed: %v", err)
	}
	live.Pause()
	live.Restore()
	select {
	case <-handler.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the run did not end")
	}
	if handler.exit != LiveExitFailed || handler.exitErr == nil || handler.exitErr.RuntimeKind != "TypeError" {
		t.Fatalf("exit = %v, err = %v", handler.exit, handler.exitErr)
	}

	// The zero context has no run.
	var ctx LiveContext
	if ctx.Deliver(core.Null()) || ctx.Interrupted() {
		t.Fatal("the zero context acted on a run")
	}
}

// ---------- the __host runtime ----------

// hostHandler records everything a live run tells the app, and its frame hints.
type hostHandler struct {
	mu       sync.Mutex
	json     []string
	bytes    []string
	warnings []string
	canvases []string
	targets  []int64
	actuals  []int64
	exit     LiveExit
	exitErr  *IsoJSError
	exited   chan struct{}
}

func newHostHandler() *hostHandler {
	return &hostHandler{exited: make(chan struct{})}
}

func (h *hostHandler) OnPosts(posts string) {
	h.mu.Lock()
	h.json = append(h.json, posts)
	h.mu.Unlock()
}

func (h *hostHandler) OnPostsBytes(post []byte) {
	h.mu.Lock()
	h.bytes = append(h.bytes, string(post))
	h.mu.Unlock()
}

func (h *hostHandler) OnExit(exit LiveExit, err *IsoJSError) {
	h.mu.Lock()
	h.exit, h.exitErr = exit, err
	h.mu.Unlock()
	close(h.exited)
}

func (h *hostHandler) OnWarning(message string) {
	h.mu.Lock()
	h.warnings = append(h.warnings, message)
	h.mu.Unlock()
}

func (h *hostHandler) OnGpuCanvas(key *string, state gpu.GpuCanvasState) {
	name := "*"
	if key != nil {
		name = *key
	}
	h.mu.Lock()
	h.canvases = append(h.canvases, fmt.Sprintf("%s:%d", name, state.State))
	h.mu.Unlock()
}

func (h *hostHandler) UpdateTarget(nanos int64) {
	h.mu.Lock()
	h.targets = append(h.targets, nanos)
	h.mu.Unlock()
}

func (h *hostHandler) ReportActual(nanos int64) {
	h.mu.Lock()
	h.actuals = append(h.actuals, nanos)
	h.mu.Unlock()
}

// seen reports what f reads of the handler, under its lock.
func (h *hostHandler) seen(f func(h *hostHandler) bool) func() bool {
	return func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return f(h)
	}
}

// waitExit waits for the run's exit and returns it.
func (h *hostHandler) waitExit(t *testing.T) (LiveExit, *IsoJSError) {
	t.Helper()
	select {
	case <-h.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the run did not end")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.exit, h.exitErr
}

// eventually fails the test unless cond holds within a few seconds.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// hostAPI is a stub program's view of its globals.
type hostAPI struct {
	cfg core.ExecuteConfig
}

func (h hostAPI) call(name string, args ...core.HostValue) (core.HostValue, error) {
	return h.callAt(nil, name, args...)
}

func (h hostAPI) callAt(at *core.Location, name string, args ...core.HostValue) (core.HostValue, error) {
	host, ok := findGlobal(h.cfg.Globals, "__host")
	if !ok {
		return core.Undefined(), errors.New("no __host")
	}
	fn, ok := host.Get(name)
	if !ok {
		return core.Undefined(), fmt.Errorf("no __host.%s", name)
	}
	return fn.CallFn(args, &core.CallContext{Location: at})
}

func (h hostAPI) input() (core.HostValue, error) {
	fn, _ := findGlobal(h.cfg.Globals, "__input")
	return fn.CallFn(nil, &core.CallContext{})
}

// startScript starts a live run of a stub program that does what script does.
func startScript(t *testing.T, script func(h hostAPI) core.Outcome, handler LiveHandler, options LiveOptions, transport FetchTransport, enc *ValueEncoder) (*LiveRun, *Program) {
	t.Helper()
	withStubEngine(t, &stubEngine{execFn: func(_ core.Compiled, cfg core.ExecuteConfig) core.Outcome {
		return script(hostAPI{cfg: cfg})
	}})
	prog, err := NewProgram("script", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}
	live, err := prog.StartLive("{\"n\":1}", handler, options, transport, enc)
	if err != nil {
		t.Fatalf("StartLive failed: %v", err)
	}
	t.Cleanup(live.Stop)
	return live, prog
}

func failed(err error) core.Outcome {
	return core.Outcome{Diagnostic: diagnose(err)}
}

func value(v core.HostValue) core.Outcome {
	return core.Outcome{Data: core.Data{Value: v}}
}

func jsonOf(v core.HostValue) string {
	return core.Data{Value: v}.ToJSONString()
}

func TestLiveHostPostsAndReceive(t *testing.T) {
	handler := newHostHandler()
	got := make(chan string, 4)
	live, _ := startScript(t, func(h hostAPI) core.Outcome {
		in, err := h.input()
		if err != nil {
			return failed(err)
		}
		if _, err := h.call("post", in); err != nil {
			return failed(err)
		}
		if _, err := h.call("post", core.NumberValue(2)); err != nil {
			return failed(err)
		}
		for i := 0; i < 2; i++ {
			m, err := h.call("receive")
			if err != nil {
				return failed(err)
			}
			got <- jsonOf(m)
		}
		_, _ = h.call("post", core.StringValue("last"))
		return value(core.StringValue("done"))
	}, handler, LiveOptions{}, nil, nil)

	// The posts of one wake-up reach the app together as the program waits.
	eventually(t, "the first posts", handler.seen(func(h *hostHandler) bool { return len(h.json) == 1 }))
	if handler.json[0] != "[{\"n\":1},2]" {
		t.Fatalf("posts = %q", handler.json[0])
	}
	if !live.IsRunning() {
		t.Fatal("expected the run to be running")
	}
	_ = live.Deliver("{\"a\":1}")
	_ = live.DeliverValue(core.StringValue("b"))
	if a, b := <-got, <-got; a != "{\"a\":1}" || b != "\"b\"" {
		t.Fatalf("received %s, %s", a, b)
	}

	// The posts after the last wait reach the app as the run ends.
	if exit, err := handler.waitExit(t); exit != LiveExitCompleted || err != nil {
		t.Fatalf("exit = %v, %v", exit, err)
	}
	live.Wait()
	if len(handler.json) != 2 || handler.json[1] != "[\"last\"]" || live.IsRunning() {
		t.Fatalf("posts = %q, running = %v", handler.json, live.IsRunning())
	}
}

func TestLiveHostNilHandler(t *testing.T) {
	live, _ := startScript(t, func(h hostAPI) core.Outcome {
		_, _ = h.call("post", core.NumberValue(1))
		_, _ = h.call("sleep", core.NumberValue(1))
		return value(core.Undefined())
	}, nil, LiveOptions{}, nil, nil)
	live.Wait()
	if live.IsRunning() {
		t.Fatal("the run kept running")
	}
}

func TestLiveHostNowPauseResume(t *testing.T) {
	handler := newHostHandler()
	got := make(chan core.HostValue, 4)
	nows := make(chan float64, 2)
	live, _ := startScript(t, func(h hostAPI) core.Outcome {
		for i := 0; i < 2; i++ {
			n, err := h.call("now")
			if err != nil {
				return failed(err)
			}
			nows <- n.Number
			m, err := h.call("receive")
			if err != nil {
				return failed(err)
			}
			got <- m
		}
		return value(core.Undefined())
	}, handler, LiveOptions{}, nil, nil)

	first := <-nows
	if first < 0 {
		t.Fatalf("now = %v", first)
	}
	// Resume needs a pause.
	var psErr *IsoJSError
	if err := live.Resume(); !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidState || psErr.ReasonText != "the run isn't paused" {
		t.Fatalf("Resume unpaused = %v", err)
	}

	// Paused, running time stops, and a delivered message is held.
	time.Sleep(5 * time.Millisecond)
	live.Pause()
	live.Pause()
	frozen := live.nowMs()
	if live.IsRunning() {
		t.Fatal("a paused run is running")
	}
	if err := live.Deliver("\"held\""); err != nil {
		t.Fatalf("Deliver while paused: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	if live.nowMs() != frozen {
		t.Fatal("running time went on while paused")
	}
	select {
	case m := <-got:
		t.Fatalf("received %s while paused", jsonOf(m))
	default:
	}

	// Resumed, the program first hears how long it was paused.
	if err := live.Resume(); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	greeting := <-got
	if kind, _ := greeting.Get("type"); kind.Str != "resumed" {
		t.Fatalf("greeting = %s", jsonOf(greeting))
	}
	if ms, _ := greeting.Get("pausedMs"); ms.Number < 30 || ms.Number != math.Round(ms.Number) {
		t.Fatalf("pausedMs = %v", ms.Number)
	}
	if second := <-nows; second < frozen || second-frozen > 1000 {
		t.Fatalf("now after resume = %v, frozen = %v", second, frozen)
	}
	if m := <-got; m.Str != "held" {
		t.Fatalf("received %s", jsonOf(m))
	}
	if exit, _ := handler.waitExit(t); exit != LiveExitCompleted {
		t.Fatalf("exit = %v", exit)
	}

	// Once ended, Pause is a no-op and Resume fails.
	live.Pause()
	if err := live.Resume(); !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidState || psErr.ReasonText != "the run has ended" {
		t.Fatalf("Resume ended = %v", err)
	}
}

func TestLiveHostRestoreUnpausesQuietly(t *testing.T) {
	got := make(chan core.HostValue, 2)
	live, _ := startScript(t, func(h hostAPI) core.Outcome {
		m, err := h.call("receive")
		if err != nil {
			return failed(err)
		}
		got <- m
		return value(core.Undefined())
	}, newHostHandler(), LiveOptions{}, nil, nil)
	live.Pause()
	_ = live.DeliverValue(core.NumberValue(7))
	live.Restore()
	if m := <-got; m.Number != 7 {
		t.Fatalf("received %s, want 7 without a greeting", jsonOf(m))
	}
}

func TestLiveHostSleep(t *testing.T) {
	handler := newHostHandler()
	took := make(chan time.Duration, 4)
	live, _ := startScript(t, func(h hostAPI) core.Outcome {
		for _, ms := range []core.HostValue{core.NumberValue(math.NaN()), core.NumberValue(-5), core.StringValue("x"), core.NumberValue(30)} {
			start := time.Now()
			if _, err := h.call("sleep", ms); err != nil {
				return failed(err)
			}
			took <- time.Since(start)
		}
		return value(core.Undefined())
	}, handler, LiveOptions{}, nil, nil)
	for i := 0; i < 3; i++ {
		if d := <-took; d > time.Second {
			t.Fatalf("a zero sleep took %v", d)
		}
	}
	if d := <-took; d < 30*time.Millisecond {
		t.Fatalf("sleep(30) took %v", d)
	}
	if exit, _ := handler.waitExit(t); exit != LiveExitCompleted {
		t.Fatalf("exit = %v", exit)
	}
	live.mu.Lock()
	left := len(live.sleeps)
	live.mu.Unlock()
	if left != 0 {
		t.Fatalf("sleeps left = %d", left)
	}
}

func TestLiveHostSleepFreezesWhilePaused(t *testing.T) {
	var woke atomic.Bool
	live, _ := startScript(t, func(h hostAPI) core.Outcome {
		if _, err := h.call("sleep", core.NumberValue(60)); err != nil {
			return failed(err)
		}
		woke.Store(true)
		return value(core.Undefined())
	}, newHostHandler(), LiveOptions{}, nil, nil)
	eventually(t, "the sleep", func() bool {
		live.mu.Lock()
		defer live.mu.Unlock()
		return len(live.sleeps) == 1
	})
	live.Pause()
	time.Sleep(120 * time.Millisecond)
	if woke.Load() {
		t.Fatal("the sleep ended while paused")
	}
	if err := live.Resume(); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	live.Wait()
	if !woke.Load() {
		t.Fatal("the sleep never ended")
	}
}

// TestLiveHostSleepInfiniteSnapshot checks a run waiting on an infinite or huge sleep snapshots,
// stops, and restores cleanly: JSON has no Infinity, so the infinite deadline is left out.
func TestLiveHostSleepInfiniteSnapshot(t *testing.T) {
	for _, ms := range []float64{math.Inf(1), 1e300, 1e22} {
		handler := newHostHandler()
		live, prog := startScript(t, func(h hostAPI) core.Outcome {
			if _, err := h.call("sleep", core.NumberValue(ms)); err != nil {
				return failed(err)
			}
			return value(core.Undefined())
		}, handler, LiveOptions{}, nil, nil)
		eventually(t, "the sleep", func() bool {
			live.mu.Lock()
			defer live.mu.Unlock()
			return len(live.sleeps) == 1
		})
		live.Pause()
		snapshot, err := live.Snapshot()
		if err != nil {
			t.Fatalf("Snapshot(sleep %v): %v", ms, err)
		}
		live.Stop()
		if exit, _ := handler.waitExit(t); exit != LiveExitInterrupted {
			t.Fatalf("sleep %v: exit = %v", ms, exit)
		}
		restored := newHostHandler()
		run, perr := RestoreLiveRun(snapshot, core.Compiled{Source: prog.compiled.Source}, "__input", restored, LiveOptions{}, nil, nil)
		if perr != nil {
			t.Fatalf("RestoreLiveRun(sleep %v): %v", ms, perr)
		}
		time.Sleep(20 * time.Millisecond)
		run.Stop()
		if exit, _ := restored.waitExit(t); exit != LiveExitInterrupted {
			t.Fatalf("sleep %v: restored exit = %v", ms, exit)
		}
	}
}

func TestLiveHostStopInterruptsWaits(t *testing.T) {
	for _, call := range []string{"receive", "sleep"} {
		t.Run(call, func(t *testing.T) {
			handler := newHostHandler()
			waiting := make(chan struct{})
			callErr := make(chan error, 1)
			live, _ := startScript(t, func(h hostAPI) core.Outcome {
				close(waiting)
				_, err := h.call(call, core.NumberValue(1e9))
				callErr <- err
				if err != nil {
					return failed(err)
				}
				return value(core.Undefined())
			}, handler, LiveOptions{}, nil, nil)
			<-waiting
			time.Sleep(10 * time.Millisecond)
			live.Stop()
			if err := <-callErr; err == nil {
				t.Fatal("the wait wasn't interrupted")
			}
			if exit, err := handler.waitExit(t); exit != LiveExitInterrupted || err != nil {
				t.Fatalf("exit = %v, %v", exit, err)
			}
			if !live.Interrupted() || live.IsRunning() {
				t.Fatal("expected an interrupted, ended run")
			}
			// Host calls after the stop fail at once.
			if _, err := (hostAPI{}).call("now"); err == nil {
				t.Fatal("expected no __host without a config")
			}
			live.Stop()
		})
	}
}

func TestLiveHostFrameHints(t *testing.T) {
	handler := newHostHandler()
	got := make(chan core.HostValue, 1)
	live, _ := startScript(t, func(h hostAPI) core.Outcome {
		m, err := h.call("receive")
		if err != nil {
			return failed(err)
		}
		got <- m
		if _, err := h.call("receive"); err != nil {
			return failed(err)
		}
		return value(core.Undefined())
	}, handler, LiveOptions{}, nil, nil)
	frames := AdoptLiveFrames(live)
	if frames.Send(Frame{T: 1, DT: 0.010}) != 0 {
		t.Fatal("Send failed")
	}
	if m := <-got; m.Object[0].Value.Str != "frame" {
		t.Fatalf("received %s", jsonOf(m))
	}
	// The frame's dt tightens the target, and the next wait reports the frame's work.
	eventually(t, "the frame's hints", handler.seen(func(h *hostHandler) bool {
		return len(h.targets) == 1 && h.targets[0] == 10_000_000 && len(h.actuals) == 1
	}))
	_ = live.Deliver("null")
	live.Wait()
}

func TestLiveHostSliceBudget(t *testing.T) {
	handler := newHostHandler()
	startScript(t, func(h hostAPI) core.Outcome {
		if _, err := h.input(); err != nil {
			return failed(err)
		}
		time.Sleep(80 * time.Millisecond) // computing, without waiting
		if _, err := h.call("now"); err != nil {
			return failed(err)
		}
		return value(core.Undefined())
	}, handler, LiveOptions{SliceBudgetMs: 20}, nil, nil)
	exit, err := handler.waitExit(t)
	if exit != LiveExitFailed || err == nil || err.Kind != ErrorSliceBudget || err.BudgetMs != 20 {
		t.Fatalf("exit = %v, %+v", exit, err)
	}
	if err.ReasonText != "the program computed for more than 20 ms without waiting" {
		t.Fatalf("reason = %q", err.ReasonText)
	}
}

// TestSliceBudgetClamp checks huge slice budgets clamp to one year instead of wrapping negative,
// which would end every slice at once.
func TestSliceBudgetClamp(t *testing.T) {
	if got := sliceBudget(50); got != 50*time.Millisecond {
		t.Fatalf("sliceBudget(50) = %v", got)
	}
	year := time.Duration(maxSliceBudgetMs) * time.Millisecond
	for _, ms := range []uint64{maxSliceBudgetMs + 1, math.MaxInt64, math.MaxUint64} {
		if got := sliceBudget(ms); got != year {
			t.Fatalf("sliceBudget(%d) = %v, want %v", ms, got, year)
		}
	}
	if now := time.Now(); !now.Add(sliceBudget(math.MaxUint64)).After(now) {
		t.Fatal("now + the clamped budget is not in the future")
	}
}

func TestLiveHostSliceBudgetSparesWaits(t *testing.T) {
	handler := newHostHandler()
	live, _ := startScript(t, func(h hostAPI) core.Outcome {
		if _, err := h.call("receive"); err != nil {
			return failed(err)
		}
		if _, err := h.call("sleep", core.NumberValue(50)); err != nil {
			return failed(err)
		}
		if _, err := h.call("now"); err != nil {
			return failed(err)
		}
		return value(core.Undefined())
	}, handler, LiveOptions{SliceBudgetMs: 20}, nil, nil)
	time.Sleep(80 * time.Millisecond)
	_ = live.Deliver("1")
	if exit, err := handler.waitExit(t); exit != LiveExitCompleted {
		t.Fatalf("exit = %v, %v", exit, err)
	}
	// The default budget is 50 ms.
	if (LiveOptions{}).sliceBudgetMs() != 50 {
		t.Fatal("the default slice budget isn't 50 ms")
	}
}

func TestLiveHostWatchAndDueOnIdleRun(t *testing.T) {
	var _ Control = (*LiveRun)(nil)
	live, _ := startScript(t, func(h hostAPI) core.Outcome {
		if _, err := h.call("receive"); err != nil {
			return failed(err)
		}
		return value(core.Undefined())
	}, newHostHandler(), LiveOptions{SliceBudgetMs: 1}, nil, nil)
	eventually(t, "the wait", func() bool {
		live.mu.Lock()
		defer live.mu.Unlock()
		return !live.busy
	})
	live.Watch()
	live.Due()
	live.mu.Lock()
	overran := live.why == whyOverrun
	live.mu.Unlock()
	if overran {
		t.Fatal("a waiting run overran")
	}
	_ = live.Deliver("1")
	live.Wait()
	live.Watch()
	live.Due()
}

// hostPosts is an encoder's posts for the __host tests.
type hostPosts struct {
	BaseEncodePosts
	mu        sync.Mutex
	ctx       LiveContext
	postFn    func(p *hostPosts, message core.HostValue) ([][]byte, core.HostValue, *Reject)
	held      [][]byte
	heldAt    time.Time
	woke      [][]byte
	delivered []string
	locations []*core.Location
	saved     core.Data
	loaded    *core.Data
	recorded  []string
	surfaces  LiveSurfaces
}

func (p *hostPosts) Post(message core.HostValue, _ time.Time) ([][]byte, core.HostValue, *Reject) {
	loc := p.ctx.PostLocation()
	p.mu.Lock()
	p.locations = append(p.locations, loc)
	fn := p.postFn
	p.mu.Unlock()
	if fn != nil {
		return fn(p, message)
	}
	return [][]byte{[]byte("post:" + jsonOf(message))}, core.BoolValue(true), nil
}

func (p *hostPosts) Due(now time.Time) [][]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.woke
	p.woke = nil
	if len(p.held) > 0 && !now.Before(p.heldAt) {
		out = append(out, p.held...)
		p.held = nil
	}
	return out
}

func (p *hostPosts) NextDue() (time.Time, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.heldAt, len(p.held) > 0
}

func (p *hostPosts) Release() [][]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.held
	p.held = nil
	return out
}

func (p *hostPosts) Delivered(message core.HostValue) {
	p.mu.Lock()
	p.delivered = append(p.delivered, jsonOf(message))
	p.mu.Unlock()
}

func (p *hostPosts) Received(message core.HostValue) [][]byte {
	return [][]byte{[]byte("recv:" + jsonOf(message))}
}

func (p *hostPosts) Surfaces() LiveSurfaces { return p.surfaces }

func (p *hostPosts) Recorded() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.recorded...)
}

func (p *hostPosts) Save() core.Data { return p.saved }

func (p *hostPosts) Load(saved core.Data) {
	p.mu.Lock()
	p.loaded = &saved
	p.mu.Unlock()
}

func hostEncoder(posts *hostPosts) *ValueEncoder {
	return NewValueEncoder(&testEncoderBackend{
		emitName: "__emit",
		liveFn: func(ctx LiveContext) EncodePosts {
			posts.mu.Lock()
			posts.ctx = ctx
			posts.mu.Unlock()
			return posts
		},
	})
}

func TestLiveHostEncoderPostsAndReceives(t *testing.T) {
	handler := newHostHandler()
	posts := &hostPosts{}
	returned := make(chan core.HostValue, 1)
	live, _ := startScript(t, func(h hostAPI) core.Outcome {
		ret, err := h.callAt(&core.Location{Line: 3, Column: 4}, "post", core.NumberValue(1))
		if err != nil {
			return failed(err)
		}
		returned <- ret
		if _, err := h.call("receive"); err != nil {
			return failed(err)
		}
		if _, err := h.call("receive"); err != nil {
			return failed(err)
		}
		return value(core.Undefined())
	}, handler, LiveOptions{}, nil, hostEncoder(posts))

	// post returns what the encoder says, and the encoder sees where the post is.
	if ret := <-returned; ret.Kind != core.KindBool || !ret.Bool {
		t.Fatalf("post returned %s", jsonOf(ret))
	}
	eventually(t, "the post's bytes", handler.seen(func(h *hostHandler) bool { return len(h.bytes) == 1 }))
	posts.mu.Lock()
	loc := posts.locations[0]
	posts.mu.Unlock()
	if loc == nil || loc.Line != 3 || loc.Column != 4 || handler.bytes[0] != "post:1" {
		t.Fatalf("location = %+v, bytes = %q", loc, handler.bytes)
	}
	if len(handler.json) != 0 {
		t.Fatalf("an encoder's run posted JSON: %q", handler.json)
	}

	// The encoder hears of delivered messages, and its bytes for received ones go out.
	_ = live.Deliver("{\"m\":1}")
	eventually(t, "the received bytes", handler.seen(func(h *hostHandler) bool { return len(h.bytes) == 2 }))
	if handler.bytes[1] != "recv:{\"m\":1}" {
		t.Fatalf("bytes = %q", handler.bytes)
	}
	posts.mu.Lock()
	delivered := append([]string(nil), posts.delivered...)
	posts.mu.Unlock()
	if len(delivered) != 1 || delivered[0] != "{\"m\":1}" {
		t.Fatalf("delivered = %q", delivered)
	}

	// The context reaches the handler, its canvases, and the GPU's view of the run.
	posts.mu.Lock()
	ctx := posts.ctx
	posts.mu.Unlock()
	if ctx.Handler() != LiveHandler(handler) {
		t.Fatal("the context has another handler")
	}
	key := "main"
	ctx.OnGpuCanvas(&key, gpu.LiveCanvasState(true))
	ctx.OnGpuCanvas(nil, gpu.UnavailableCanvasState("no GPU"))
	if handler.canvases[0] != "main:0" || handler.canvases[1] != "*:1" {
		t.Fatalf("canvases = %q", handler.canvases)
	}
	var gctx gpu.LiveContext = ctx.Gpu()
	if gctx.Interrupted() || gctx.PostLocation() == nil {
		t.Fatal("the GPU's context differs")
	}
	gctx.Deliver(core.StringValue("from-gpu"))
	if exit, err := handler.waitExit(t); exit != LiveExitCompleted {
		t.Fatalf("exit = %v, %v", exit, err)
	}
	if !ctx.Interrupted() && ctx.Deliver(core.Null()) {
		t.Fatal("the context delivered to an ended run")
	}
}

func TestLiveHostEncoderHeldPostsComeDue(t *testing.T) {
	handler := newHostHandler()
	posts := &hostPosts{postFn: func(p *hostPosts, message core.HostValue) ([][]byte, core.HostValue, *Reject) {
		p.mu.Lock()
		p.held = append(p.held, []byte("late:"+jsonOf(message)))
		p.heldAt = time.Now().Add(30 * time.Millisecond)
		p.mu.Unlock()
		return nil, core.Undefined(), nil
	}}
	live, _ := startScript(t, func(h hostAPI) core.Outcome {
		if _, err := h.call("post", core.NumberValue(1)); err != nil {
			return failed(err)
		}
		if _, err := h.call("receive"); err != nil {
			return failed(err)
		}
		return value(core.Undefined())
	}, handler, LiveOptions{}, nil, hostEncoder(posts))

	// The timer wakes the waiting program to hand over the post as it comes due.
	eventually(t, "the held post", handler.seen(func(h *hostHandler) bool { return len(h.bytes) == 1 }))
	if handler.bytes[0] != "late:1" {
		t.Fatalf("bytes = %q", handler.bytes)
	}

	// The context's Wake has the encoder asked again.
	posts.mu.Lock()
	posts.woke = [][]byte{[]byte("woken")}
	ctx := posts.ctx
	posts.mu.Unlock()
	ctx.Wake()
	eventually(t, "the woken post", handler.seen(func(h *hostHandler) bool { return len(h.bytes) == 2 }))
	if handler.bytes[1] != "woken" {
		t.Fatalf("bytes = %q", handler.bytes)
	}
	_ = live.Deliver("0")
	live.Wait()
}

func TestLiveHostEncoderDeliversFromPost(t *testing.T) {
	handler := newHostHandler()
	posts := &hostPosts{postFn: func(p *hostPosts, message core.HostValue) ([][]byte, core.HostValue, *Reject) {
		// The encoder delivers to its own run while handling a post.
		if !p.ctx.Deliver(core.StringValue("echo:" + jsonOf(message))) {
			return nil, core.Undefined(), FailureReject(core.Failure{Kind: "Error", Message: "not taken"})
		}
		return nil, core.Undefined(), nil
	}}
	got := make(chan string, 1)
	startScript(t, func(h hostAPI) core.Outcome {
		if _, err := h.call("post", core.NumberValue(5)); err != nil {
			return failed(err)
		}
		m, err := h.call("receive")
		if err != nil {
			return failed(err)
		}
		got <- m.Str
		return value(core.Undefined())
	}, handler, LiveOptions{}, nil, hostEncoder(posts))
	if m := <-got; m != "echo:5" {
		t.Fatalf("received %q", m)
	}
	handler.waitExit(t)
	posts.mu.Lock()
	defer posts.mu.Unlock()
	if len(posts.delivered) != 1 || posts.delivered[0] != "\"echo:5\"" {
		t.Fatalf("delivered = %q", posts.delivered)
	}
}

func TestLiveHostEncoderRejects(t *testing.T) {
	cases := []struct {
		name   string
		reject *Reject
		check  func(t *testing.T, callErr error, exit LiveExit, err *IsoJSError, live *LiveRun)
	}{
		{"throw", ThrowReject(core.StringValue("caught")), func(t *testing.T, callErr error, exit LiveExit, err *IsoJSError, _ *LiveRun) {
			var thrown *core.ThrownError
			if !errors.As(callErr, &thrown) || thrown.Value.Str != "caught" {
				t.Fatalf("call error = %v", callErr)
			}
		}},
		{"failure", FailureReject(core.Failure{Kind: "QuotaError", Message: "too big"}), func(t *testing.T, _ error, exit LiveExit, err *IsoJSError, _ *LiveRun) {
			if exit != LiveExitFailed || err == nil || err.RuntimeKind != "QuotaError" {
				t.Fatalf("exit = %v, %+v", exit, err)
			}
		}},
		{"function", FunctionReject(1), func(t *testing.T, callErr error, _ LiveExit, _ *IsoJSError, _ *LiveRun) {
			if callErr == nil || !strings.Contains(callErr.Error(), "Argument 1 to __host.post contains a function") {
				t.Fatalf("call error = %v", callErr)
			}
		}},
		{"end", EndReject(core.Failure{Kind: "Fatal", Message: "stop"}), func(t *testing.T, _ error, exit LiveExit, err *IsoJSError, live *LiveRun) {
			if exit != LiveExitFailed || err == nil || err.RuntimeKind != "Fatal" || err.ReasonText != "stop" || !live.Interrupted() {
				t.Fatalf("exit = %v, %+v", exit, err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := newHostHandler()
			posts := &hostPosts{postFn: func(*hostPosts, core.HostValue) ([][]byte, core.HostValue, *Reject) {
				return nil, core.Undefined(), tc.reject
			}}
			callErr := make(chan error, 1)
			live, _ := startScript(t, func(h hostAPI) core.Outcome {
				_, err := h.call("post", core.NumberValue(1))
				callErr <- err
				if err != nil {
					return failed(err)
				}
				return value(core.Undefined())
			}, handler, LiveOptions{}, nil, hostEncoder(posts))
			ce := <-callErr
			exit, err := handler.waitExit(t)
			tc.check(t, ce, exit, err, live)
		})
	}
}

func TestLiveHostEncoderRefusesMarkers(t *testing.T) {
	handler := newHostHandler()
	errs := make(chan error, 5)
	startScript(t, func(h hostAPI) core.Outcome {
		marker := core.MarkedFunctionValue(1)
		_, err := h.call("post", core.NumberValue(1), marker)
		errs <- err
		_, err = h.call("receive", marker)
		errs <- err
		_, err = h.call("sleep", core.ArrayValue([]core.HostValue{marker}))
		errs <- err
		_, err = h.call("now", marker)
		errs <- err
		_, err = h.call("fetch", marker)
		errs <- err
		return value(core.Undefined())
	}, handler, LiveOptions{}, nil, hostEncoder(&hostPosts{}))
	for _, want := range []string{
		"Argument 2 to __host.post", "Argument 1 to __host.receive", "Argument 1 to __host.sleep",
		"Argument 1 to __host.now", "Argument 1 to __host.fetch",
	} {
		err := <-errs
		var thrown *core.ThrownError
		if !errors.As(err, &thrown) || thrown.Value.ErrKind != "TypeError" || !strings.Contains(thrown.Value.ErrMsg, want) {
			t.Fatalf("error = %v, want %s", err, want)
		}
	}
	handler.waitExit(t)
}

// gpuSurfaces is an encoder's surfaces that count GPU work and keep pixels.
type gpuSurfaces struct {
	recordedSurfaces
}

func (s *gpuSurfaces) Stats() gpu.GpuStats {
	return gpu.GpuStats{Batches: 3, Presents: 2}
}

func (s *gpuSurfaces) Pixels(key string) (uint32, uint32, []byte, bool) {
	if key != "main" {
		return 0, 0, nil, false
	}
	return 1, 1, []byte{1, 2, 3, 4}, true
}

func TestLiveHostGpuHooks(t *testing.T) {
	release := make(chan struct{})
	block := func(h hostAPI) core.Outcome {
		<-release
		return value(core.Undefined())
	}

	// Without an encoder, there is no GPU.
	plain, _ := startScript(t, block, newHostHandler(), LiveOptions{}, nil, nil)
	if _, ok := plain.GpuStats(); ok {
		t.Fatal("stats without an encoder")
	}
	if plain.GpuPosted() != nil {
		t.Fatal("posted batches without an encoder")
	}
	if _, _, _, ok := plain.GpuPixels("main"); ok {
		t.Fatal("pixels without an encoder")
	}

	// An encoder's surfaces count the GPU's work and keep its pixels.
	posts := &hostPosts{
		surfaces: &gpuSurfaces{recordedSurfaces{attached: map[string][2]uint32{}}},
		recorded: []string{"batch-1", "batch-2"},
	}
	live, _ := startScript(t, block, newHostHandler(), LiveOptions{}, nil, hostEncoder(posts))
	if stats, ok := live.GpuStats(); !ok || stats.Batches != 3 || stats.Presents != 2 {
		t.Fatalf("stats = %+v, %v", stats, ok)
	}
	if posted := live.GpuPosted(); len(posted) != 2 || posted[1] != "batch-2" {
		t.Fatalf("posted = %q", posted)
	}
	if w, h, px, ok := live.GpuPixels("main"); !ok || w != 1 || h != 1 || len(px) != 4 {
		t.Fatalf("pixels = %d×%d %v %v", w, h, px, ok)
	}
	if _, _, _, ok := live.GpuPixels("other"); ok {
		t.Fatal("pixels of an unknown canvas")
	}

	// Surfaces that count nothing report no stats.
	bare := &hostPosts{surfaces: &recordedSurfaces{attached: map[string][2]uint32{}}}
	other, _ := startScript(t, block, newHostHandler(), LiveOptions{}, nil, hostEncoder(bare))
	if _, ok := other.GpuStats(); ok {
		t.Fatal("stats from surfaces that count nothing")
	}
	if !other.AttachSurface("main", &gpu.GpuSurface{}, 2, 2) {
		t.Fatal("the surfaces didn't take a surface")
	}
	close(release)
	plain.Wait()
	live.Wait()
	other.Wait()
}

// fakeTransport answers fetches as respond says, recording requests and cancellations.
type fakeTransport struct {
	mu       sync.Mutex
	started  []FetchRequest
	canceled []uint64
	respond  func(request FetchRequest, completion *FetchCompletion)
}

func (f *fakeTransport) Start(request FetchRequest, completion *FetchCompletion) {
	f.mu.Lock()
	f.started = append(f.started, request)
	respond := f.respond
	f.mu.Unlock()
	if respond != nil {
		respond(request, completion)
	}
}

func (f *fakeTransport) Cancel(id uint64) {
	f.mu.Lock()
	f.canceled = append(f.canceled, id)
	f.mu.Unlock()
}

const fetchURL = "https://93.184.216.34/data"

var fetchHosts = []string{"93.184.216.34"}

func fetchScript(results chan<- core.HostValue, errs chan<- error, request core.HostValue) func(h hostAPI) core.Outcome {
	return func(h hostAPI) core.Outcome {
		res, err := h.call("fetch", request)
		if err != nil {
			errs <- err
			return failed(err)
		}
		results <- res
		return value(res)
	}
}

func TestLiveHostFetch(t *testing.T) {
	handler := newHostHandler()
	transport := &fakeTransport{respond: func(_ FetchRequest, c *FetchCompletion) {
		c.Succeed(FetchResponse{Status: 200, Body: []byte("ok")})
	}}
	results := make(chan core.HostValue, 1)
	startScript(t, fetchScript(results, nil, core.StringValue(fetchURL)), handler, LiveOptions{HTTPSHosts: fetchHosts}, transport, nil)
	res := <-results
	if status, _ := res.Get("status"); status.Number != 200 {
		t.Fatalf("response = %s", jsonOf(res))
	}
	if body, _ := res.Get("body"); body.Str != "ok" {
		t.Fatalf("response = %s", jsonOf(res))
	}
	if exit, _ := handler.waitExit(t); exit != LiveExitCompleted {
		t.Fatalf("exit = %v", exit)
	}
	transport.mu.Lock()
	defer transport.mu.Unlock()
	if len(transport.started) != 1 || transport.started[0].URL != fetchURL {
		t.Fatalf("requests = %+v", transport.started)
	}
}

func TestLiveHostFetchDenied(t *testing.T) {
	cases := []struct {
		name      string
		options   LiveOptions
		transport FetchTransport
		request   core.HostValue
		kind      string
		warning   string
	}{
		{"no capability", LiveOptions{}, &fakeTransport{}, core.StringValue(fetchURL), "CapabilityDenied", "CapabilityDenied: this widget has no https capability"},
		{"no transport", LiveOptions{HTTPSHosts: fetchHosts}, nil, core.StringValue(fetchURL), "CapabilityDenied", "CapabilityDenied: this widget has no https capability"},
		{"other host", LiveOptions{HTTPSHosts: []string{"example.com"}}, &fakeTransport{}, core.StringValue(fetchURL), "CapabilityDenied", "CapabilityDenied: 93.184.216.34 isn't among the hosts this widget may reach"},
		{"bad request", LiveOptions{HTTPSHosts: fetchHosts}, &fakeTransport{}, core.NumberValue(1), "Network", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := newHostHandler()
			errs := make(chan error, 1)
			startScript(t, fetchScript(nil, errs, tc.request), handler, tc.options, tc.transport, nil)
			err := <-errs
			var thrown *core.ThrownError
			if !errors.As(err, &thrown) || thrown.Value.ErrKind != tc.kind {
				t.Fatalf("error = %v, want %s", err, tc.kind)
			}
			exit, exitErr := handler.waitExit(t)
			if exit != LiveExitFailed || exitErr.RuntimeKind != tc.kind {
				t.Fatalf("exit = %v, %+v", exit, exitErr)
			}
			if tc.warning == "" {
				if len(handler.warnings) != 0 {
					t.Fatalf("warnings = %q", handler.warnings)
				}
			} else if len(handler.warnings) != 1 || handler.warnings[0] != tc.warning {
				t.Fatalf("warnings = %q", handler.warnings)
			}
		})
	}
}

func TestLiveHostFetchHeldWhilePausedAndSnapshotRefused(t *testing.T) {
	handler := newHostHandler()
	answer := make(chan *FetchCompletion, 1)
	transport := &fakeTransport{respond: func(_ FetchRequest, c *FetchCompletion) { answer <- c }}
	results := make(chan core.HostValue, 1)
	live, _ := startScript(t, fetchScript(results, nil, core.StringValue(fetchURL)), handler, LiveOptions{HTTPSHosts: fetchHosts}, transport, nil)
	completion := <-answer

	// A paused run with a fetch in flight can't be saved.
	live.Pause()
	_, err := live.Snapshot()
	var psErr *IsoJSError
	if !errors.As(err, &psErr) || psErr.Kind != ErrorSnapshot {
		t.Fatalf("Snapshot during a fetch = %v", err)
	}

	// The fetch's result waits for the run to resume.
	completion.Succeed(FetchResponse{Status: 204})
	select {
	case res := <-results:
		t.Fatalf("got %s while paused", jsonOf(res))
	case <-time.After(50 * time.Millisecond):
	}
	if err := live.Resume(); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if status, _ := (<-results).Get("status"); status.Number != 204 {
		t.Fatalf("status = %v", status.Number)
	}
	handler.waitExit(t)
}

func TestLiveHostStopCancelsFetch(t *testing.T) {
	handler := newHostHandler()
	started := make(chan struct{})
	transport := &fakeTransport{respond: func(FetchRequest, *FetchCompletion) { close(started) }}
	live, _ := startScript(t, fetchScript(nil, make(chan error, 1), core.StringValue(fetchURL)), handler, LiveOptions{HTTPSHosts: fetchHosts}, transport, nil)
	<-started
	live.Stop()
	if exit, _ := handler.waitExit(t); exit != LiveExitInterrupted {
		t.Fatalf("exit = %v", exit)
	}
	eventually(t, "the canceled request", func() bool {
		transport.mu.Lock()
		defer transport.mu.Unlock()
		return len(transport.canceled) == 1 && transport.canceled[0] == transport.started[0].ID
	})
}

func TestLiveHostSnapshotErrors(t *testing.T) {
	release := make(chan struct{})
	live, _ := startScript(t, func(h hostAPI) core.Outcome {
		<-release
		return value(core.Undefined())
	}, newHostHandler(), LiveOptions{}, nil, nil)
	var psErr *IsoJSError
	if _, err := live.Snapshot(); !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidState || psErr.ReasonText != "pause the run first" {
		t.Fatalf("Snapshot running = %v", err)
	}
	close(release)
	live.Wait()
	if _, err := live.Snapshot(); !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidState || psErr.ReasonText != "the run has ended" {
		t.Fatalf("Snapshot ended = %v", err)
	}

	// Bytes that aren't a snapshot are refused.
	for name, bytes := range map[string]string{
		"corrupt": "{not json",
		"format":  "{\"format\":\"other\",\"version\":1,\"input\":\"{}\"}",
		"version": "{\"format\":\"isojs-live\",\"version\":99,\"input\":\"{}\"}",
		"input":   "{\"format\":\"isojs-live\",\"version\":1,\"input\":\"{bad\"}",
		"encoder": "{\"format\":\"isojs-live\",\"version\":1,\"input\":\"{}\",\"encoder\":{\"a\":1}}",
	} {
		var enc *ValueEncoder
		if name == "encoder" {
			// The encoder state must parse back as the value it saved.
			bytes = "{\"format\":\"isojs-live\",\"version\":1,\"input\":\"{}\",\"encoder\":\"x\"}"
			enc = hostEncoder(&hostPosts{})
			run, err := RestoreLiveRun([]byte(bytes), core.Compiled{}, "__input", newHostHandler(), LiveOptions{}, nil, enc)
			if err != nil {
				t.Fatalf("%s: RestoreLiveRun = %v", name, err)
			}
			run.Stop()
			continue
		}
		run, err := RestoreLiveRun([]byte(bytes), core.Compiled{}, "__input", newHostHandler(), LiveOptions{}, nil, nil)
		if run != nil || err == nil || err.Kind != ErrorSnapshot {
			t.Fatalf("%s: run = %v, err = %v", name, run, err)
		}
	}
}

func TestLiveHostSnapshotRestore(t *testing.T) {
	handler := newHostHandler()
	posts := &hostPosts{saved: core.Data{Value: core.ObjectValue(core.HostField{Key: "frame", Value: core.NumberValue(3)})}}
	sleeping := make(chan struct{})
	live, prog := startScript(t, func(h hostAPI) core.Outcome {
		close(sleeping)
		if _, err := h.call("sleep", core.NumberValue(250)); err != nil {
			return failed(err)
		}
		return value(core.Undefined())
	}, handler, LiveOptions{}, nil, hostEncoder(posts))
	<-sleeping
	eventually(t, "the sleep", func() bool {
		live.mu.Lock()
		defer live.mu.Unlock()
		return len(live.sleeps) == 1
	})
	time.Sleep(50 * time.Millisecond)
	live.Pause()
	snapshot, err := live.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	// Snapshot leaves the run paused; another snapshot is the same state.
	if !live.isPaused() {
		t.Fatal("Snapshot unpaused the run")
	}
	var state snapshotState
	if err := json.Unmarshal(snapshot, &state); err != nil {
		t.Fatalf("snapshot isn't JSON: %v", err)
	}
	if state.Input != "{\"n\":1}" || state.Clock < 50 || len(state.Sleeps) != 1 || state.Sleeps["1"] < 250 || string(state.Encoder) != "{\"frame\":3}" {
		t.Fatalf("state = %+v (encoder %s)", state, state.Encoder)
	}
	live.Stop()
	if exit, _ := handler.waitExit(t); exit != LiveExitInterrupted {
		t.Fatalf("exit = %v", exit)
	}
	time.Sleep(20 * time.Millisecond)

	// Restored, the run has its input, time, sleeps and encoder state back, and hears it
	// resumed first.
	restored := newHostHandler()
	posts2 := &hostPosts{}
	type seen struct {
		input    core.HostValue
		greeting core.HostValue
		now      float64
		slept    time.Duration
	}
	got := make(chan seen, 1)
	withStubEngine(t, &stubEngine{execFn: func(_ core.Compiled, cfg core.ExecuteConfig) core.Outcome {
		h := hostAPI{cfg: cfg}
		var s seen
		var err error
		if s.input, err = h.input(); err != nil {
			return failed(err)
		}
		if s.greeting, err = h.call("receive"); err != nil {
			return failed(err)
		}
		n, _ := h.call("now")
		s.now = n.Number
		start := time.Now()
		if _, err = h.call("sleep", core.NumberValue(1e6)); err != nil {
			return failed(err)
		}
		s.slept = time.Since(start)
		got <- s
		return value(core.Undefined())
	}})
	// Drop the compiling engine so the restored run uses the stub installed above.
	run, perr := RestoreLiveRun(snapshot, core.Compiled{Source: prog.compiled.Source}, "__input", restored, LiveOptions{}, nil, hostEncoder(posts2))
	if perr != nil {
		t.Fatalf("RestoreLiveRun: %v", perr)
	}
	s := <-got
	if jsonOf(s.input) != "{\"n\":1}" {
		t.Fatalf("input = %s", jsonOf(s.input))
	}
	if kind, _ := s.greeting.Get("type"); kind.Str != "resumed" {
		t.Fatalf("greeting = %s", jsonOf(s.greeting))
	}
	if ms, _ := s.greeting.Get("pausedMs"); ms.Number < 20 {
		t.Fatalf("pausedMs = %v", ms.Number)
	}
	if s.now < state.Clock {
		t.Fatalf("now = %v, before the saved clock %v", s.now, state.Clock)
	}
	if s.slept > 2*time.Second {
		t.Fatalf("the restored sleep took %v, not its saved remainder", s.slept)
	}
	if exit, _ := restored.waitExit(t); exit != LiveExitCompleted {
		t.Fatalf("exit = %v", exit)
	}
	run.Wait()
	posts2.mu.Lock()
	defer posts2.mu.Unlock()
	if posts2.loaded == nil || jsonOf(posts2.loaded.Value) != "{\"frame\":3}" {
		t.Fatalf("loaded = %+v", posts2.loaded)
	}
}

func TestLiveErrorKinds(t *testing.T) {
	if ErrorSliceBudget != ErrorInvalidState+1 || ErrorSnapshot != ErrorSliceBudget+1 {
		t.Fatal("the live run's error kinds moved")
	}
	err := &IsoJSError{Kind: ErrorSliceBudget, ReasonText: "over", BudgetMs: 5}
	if err.Error() != "over" || err.BudgetMs != 5 {
		t.Fatalf("err = %v", err)
	}
}

// ---------- focused unit tests of the run's branches ----------

// idleRun returns a run that was never started: its host functions and app calls are called
// directly, without a program.
func idleRun(t *testing.T, options LiveOptions, transport FetchTransport, enc *ValueEncoder) *LiveRun {
	// Build an unstarted LiveRun and mark it ended during cleanup so scheduled watches exit promptly.
	t.Helper()
	run := newLiveRun(core.Compiled{}, "__input", "{}", core.ObjectValue(), nil, options, transport, enc)
	t.Cleanup(func() {
		// Ended, any watch still scheduled returns at once.
		run.mu.Lock()
		run.ended = true
		run.mu.Unlock()
		run.cancel()
	})
	return run
}

func TestLiveContextZeroValue(t *testing.T) {
	// Verify every method on a zero-value LiveContext is a safe no-op.
	var c LiveContext
	if c.Deliver(core.NumberValue(1)) {
		t.Fatal("the zero context took a message")
	}
	if c.Interrupted() {
		t.Fatal("the zero context is interrupted")
	}
	c.Wake()
	if c.PostLocation() != nil {
		t.Fatal("the zero context has a post location")
	}
	if c.Handler() != nil {
		t.Fatal("the zero context has a handler")
	}
	key := "main"
	c.OnGpuCanvas(&key, gpu.GpuCanvasState{State: gpu.CanvasLive})
	c.OnGpuCanvas(nil, gpu.GpuCanvasState{State: gpu.CanvasLost})
	c.Gpu().Deliver(core.Null())
}

func TestLiveRunProgramLines(t *testing.T) {
	// Verify LiveOptions.ProgramLines is forwarded to the runtime configuration.
	got := make(chan *core.ProgramLineRange, 1)
	live, _ := startScript(t, func(h hostAPI) core.Outcome {
		got <- h.cfg.ProgramLines
		return value(core.Undefined())
	}, newHostHandler(), LiveOptions{ProgramLines: &ProgramLines{First: 3, Last: 9}}, nil, nil)
	lines := <-got
	if lines == nil || lines.First != 3 || lines.Last != 9 {
		t.Fatalf("program lines = %+v", lines)
	}
	live.Wait()
}

func TestLiveHostInputRefusesMarker(t *testing.T) {
	handler := newHostHandler()
	errs := make(chan error, 1)
	startScript(t, func(h hostAPI) core.Outcome {
		fn, _ := findGlobal(h.cfg.Globals, "__input")
		_, err := fn.CallFn([]core.HostValue{core.MarkedFunctionValue(1)}, &core.CallContext{})
		errs <- err
		return value(core.Undefined())
	}, handler, LiveOptions{}, nil, hostEncoder(&hostPosts{}))
	err := <-errs
	var thrown *core.ThrownError
	if !errors.As(err, &thrown) || thrown.Value.ErrKind != "TypeError" || !strings.Contains(thrown.Value.ErrMsg, "Argument 1 to __input") {
		t.Fatalf("error = %v", err)
	}
	handler.waitExit(t)
}

func TestLiveHostPostFailsOnceStopping(t *testing.T) {
	// A run that went over its slice budget fails its next post.
	overran := idleRun(t, LiveOptions{}, nil, nil)
	overran.why = whyOverrun
	if _, err := overran.hostPost([]core.HostValue{core.NumberValue(1)}, nil); !errors.Is(err, errInterrupted) {
		t.Fatalf("post after an overrun = %v", err)
	}

	// So does an interrupted one; neither queues the post.
	stopped := idleRun(t, LiveOptions{}, nil, nil)
	stopped.interrupted.Store(true)
	if _, err := stopped.hostPost([]core.HostValue{core.NumberValue(1)}, nil); !errors.Is(err, errInterrupted) {
		t.Fatalf("post after an interrupt = %v", err)
	}
	for _, run := range []*LiveRun{overran, stopped} {
		run.mu.Lock()
		queued := len(run.outJSON)
		run.mu.Unlock()
		if queued != 0 {
			t.Fatalf("a refused post was queued: %d", queued)
		}
	}
}

func TestLiveStartFetchOverBudget(t *testing.T) {
	run := idleRun(t, LiveOptions{HTTPSHosts: fetchHosts}, &fakeTransport{}, nil)
	// The budget is full: every fetch it allows is in flight.
	for i := 0; i < 100 && run.budget.Admit() == nil; i++ {
	}
	request := core.StringValue(fetchURL)
	slot := run.startFetch(&request)
	run.mu.Lock()
	done, rej, denied, fetching := slot.done, slot.reject, slot.denied, run.fetching
	run.mu.Unlock()
	if !done || rej == nil || rej.Kind != "RateLimited" || denied != "" || fetching != 1 {
		t.Fatalf("slot = %v %+v %q, fetching = %d", done, rej, denied, fetching)
	}
}

func TestLiveWatchReschedules(t *testing.T) {
	cases := []struct {
		name  string
		setup func(l *LiveRun, now time.Time)
	}{
		{
			// A slow host call inside the slice: past the budget, but the time is the host's.
			"host call", func(l *LiveRun, now time.Time) {
				l.sliceStart = now.Add(-200 * time.Millisecond)
				l.hostDepth = 1
				l.hostSince = now.Add(-10 * time.Millisecond)
			},
		},
		{
			// The watch fires on time, but host time earlier in the slice leaves budget.
			"budget left", func(l *LiveRun, now time.Time) {
				l.sliceStart = now.Add(-80 * time.Millisecond)
				l.hostTime = 60 * time.Millisecond
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run := idleRun(t, LiveOptions{SliceBudgetMs: 50}, nil, nil)
			run.mu.Lock()
			run.busy = true
			tc.setup(run, time.Now())
			run.mu.Unlock()
			run.Watch()
			run.mu.Lock()
			armed, why := run.armed, run.why
			// Ended, the rescheduled watch does nothing.
			run.ended = true
			run.mu.Unlock()
			if !armed || why != whyNone {
				t.Fatalf("armed = %v, why = %v", armed, why)
			}
		})
	}
}

func TestLiveRestoreUnpausedIsNoOp(t *testing.T) {
	run := idleRun(t, LiveOptions{}, nil, nil)
	run.mu.Lock()
	wake, base := run.wake, run.base
	run.mu.Unlock()
	run.Restore()
	run.mu.Lock()
	defer run.mu.Unlock()
	if run.wake != wake || run.base != base || run.paused {
		t.Fatal("Restore of a running run woke it or reset its clock")
	}
	if len(run.queue) != 0 {
		t.Fatalf("Restore queued %d messages", len(run.queue))
	}
}

func TestLiveConcurrentResume(t *testing.T) {
	run := idleRun(t, LiveOptions{}, nil, nil)
	run.Pause()
	const callers = 8
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- run.Resume()
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	succeeded := 0
	for err := range errs {
		if err == nil {
			succeeded++
			continue
		}
		var psErr *IsoJSError
		if !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidState || psErr.ReasonText != "the run isn't paused" {
			t.Fatalf("Resume = %v", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("%d Resumes succeeded, want 1", succeeded)
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	if run.paused || len(run.queue) != 1 {
		t.Fatalf("paused = %v, queued = %d", run.paused, len(run.queue))
	}
	if kind, _ := run.queue[0].Get("type"); kind.Str != "resumed" {
		t.Fatalf("queued %s", jsonOf(run.queue[0]))
	}
}

// TestLiveQueueCompactsAndResumeGreetsFirst verifies that draining the inbox releases
// its backing array and that Resume delivers the resumed greeting before messages queued
// while paused.
func TestLiveQueueCompactsAndResumeGreetsFirst(t *testing.T) {
	// Echo every received message until a quit message arrives.
	h := newHostHandler()
	live, _ := startScript(t, func(api hostAPI) core.Outcome {
		for {
			msg, err := api.call("receive")
			if err != nil {
				return failed(err)
			}
			if _, err := api.call("post", msg); err != nil {
				return failed(err)
			}
			if kind, ok := msg.Get("type"); ok && kind.Str == "quit" {
				return value(core.Undefined())
			}
		}
	}, h, LiveOptions{}, nil, nil)

	// Drain several messages and confirm the emptied queue releases its backing array.
	for i := 0; i < 6; i++ {
		if err := live.Deliver(fmt.Sprintf(`{"type":"msg","n":%d}`, i)); err != nil {
			t.Fatalf("Deliver %d: %v", i, err)
		}
		want := i + 1
		eventually(t, "message echoed", h.seen(func(h *hostHandler) bool { return len(h.json) >= want }))
	}
	live.mu.Lock()
	empty := live.queue == nil
	live.mu.Unlock()
	if !empty {
		t.Fatalf("expected drained queue to release backing array (nil)")
	}

	// Pause, queue a message while paused, then Resume and verify ordering.
	live.Pause()
	if err := live.Deliver(`{"type":"after-pause"}`); err != nil {
		t.Fatalf("Deliver while paused: %v", err)
	}
	if err := live.Resume(); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	eventually(t, "after-pause echoed", h.seen(func(h *hostHandler) bool {
		return strings.Contains(strings.Join(h.json, ","), `"type":"after-pause"`)
	}))
	if err := live.Deliver(`{"type":"quit"}`); err != nil {
		t.Fatalf("Deliver quit: %v", err)
	}
	if exit, err := h.waitExit(t); exit != LiveExitCompleted || err != nil {
		t.Fatalf("exit = (%v, %v), want Completed", exit, err)
	}

	h.mu.Lock()
	joined := strings.Join(h.json, ",")
	h.mu.Unlock()
	resumedIdx := strings.Index(joined, `"type":"resumed"`)
	afterIdx := strings.Index(joined, `"type":"after-pause"`)
	if resumedIdx < 0 || afterIdx < 0 || resumedIdx >= afterIdx {
		t.Fatalf("expected resumed before after-pause in posts: %s", joined)
	}
}

func TestLiveSleepDurationClamping(t *testing.T) {
	cases := []struct {
		name string
		ms   float64
		want time.Duration
	}{
		{name: "negative", ms: -5, want: 0},
		{name: "zero", ms: 0, want: 0},
		{name: "nan", ms: math.NaN(), want: 0},
		{name: "normal", ms: 25, want: 25 * time.Millisecond},
		{name: "overflow", ms: 1e18, want: maxSleepDuration},
		{name: "inf", ms: math.Inf(1), want: maxSleepDuration},
	}
	for _, tc := range cases {
		if got := sleepDuration(tc.ms); got != tc.want {
			t.Fatalf("sleepDuration(%s=%v) = %v, want %v", tc.name, tc.ms, got, tc.want)
		}
	}
}
