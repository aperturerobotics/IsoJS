package live

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeMetrics struct {
	mu         sync.Mutex
	cpuSamples []float64
	rssSamples []uint64
	cpuIdx     int
	rssIdx     int
}

func (m *fakeMetrics) CPUSeconds() float64 {
	// Return the next scripted CPU sample, clamping to the last value.
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.cpuSamples) == 0 {
		return 0
	}
	if m.cpuIdx >= len(m.cpuSamples) {
		return m.cpuSamples[len(m.cpuSamples)-1]
	}
	v := m.cpuSamples[m.cpuIdx]
	m.cpuIdx++
	return v
}

func (m *fakeMetrics) RSSKB() uint64 {
	// Return the next scripted RSS sample, clamping to the last value.
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.rssSamples) == 0 {
		return 0
	}
	if m.rssIdx >= len(m.rssSamples) {
		return m.rssSamples[len(m.rssSamples)-1]
	}
	v := m.rssSamples[m.rssIdx]
	m.rssIdx++
	return v
}

type fakeClock struct {
	mu   sync.Mutex
	cur  time.Time
	step time.Duration
}

func (c *fakeClock) Now() time.Time {
	// Advance the deterministic clock by one step per observation.
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.cur
	c.cur = c.cur.Add(c.step)
	return t
}

func (c *fakeClock) Sleep(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cur = c.cur.Add(d)
}

type stubProgram struct {
	startErr error
	run      LiveRun
}

func (p *stubProgram) StartLive(_ string, _ LiveHandler, _ LiveOptions) (LiveRun, error) {
	if p.startErr != nil {
		return nil, p.startErr
	}
	return p.run, nil
}

type stubRun struct {
	deliverErr error
	pauseErr   error
	stopped    bool
}

func (r *stubRun) Deliver(_ string) error { return r.deliverErr }
func (r *stubRun) Pause() error           { return r.pauseErr }
func (r *stubRun) Stop()                  { r.stopped = true }

type captureHandler struct {
	mu    sync.Mutex
	posts [][]string
	exits []LiveExit
	ready chan struct{}
}

func newCaptureHandler() *captureHandler {
	return &captureHandler{ready: make(chan struct{}, 16)}
}

func (h *captureHandler) OnPostsBytes(_ [][]byte) {}
func (h *captureHandler) OnPosts(messages []string) {
	h.mu.Lock()
	h.posts = append(h.posts, messages)
	h.mu.Unlock()
	select {
	case h.ready <- struct{}{}:
	default:
	}
}
func (h *captureHandler) OnWarning(_ string)                      {}
func (h *captureHandler) OnGpuCanvas(_ *string, _ GpuCanvasState) {}
func (h *captureHandler) OnExit(exit LiveExit) {
	h.mu.Lock()
	h.exits = append(h.exits, exit)
	h.mu.Unlock()
}

func TestLiveExitFormatting(t *testing.T) {
	cases := []struct {
		exit LiveExit
		want string
	}{
		{LiveExit{Kind: LiveExitStopped}, "Stopped"},
		{LiveExit{Kind: LiveExitCompleted}, "Completed"},
		{LiveExit{Kind: LiveExitFailed, Detail: "boom"}, "Failed(boom)"},
		{LiveExit{Kind: LiveExitKind(99)}, "Unknown(99)"},
	}
	for _, tc := range cases {
		if got := tc.exit.String(); got != tc.want {
			t.Fatalf("LiveExit.String() = %q, want %q", got, tc.want)
		}
	}
}

func TestTimingHandler(t *testing.T) {
	// Verify default construction handles zero arguments without panicking.
	defHandler, defCh := NewTimingHandler(0, nil, nil)
	defHandler.OnPostsBytes([][]byte{{1, 2}})
	key := "k"
	defHandler.OnGpuCanvas(&key, GpuCanvasState{})
	defHandler.OnPosts([]string{"a"})
	if ts := <-defCh; ts.IsZero() {
		t.Fatal("expected non-zero timestamp from default clock")
	}

	// Verify warning, exit filtering, and non-blocking post delivery.
	var errBuf bytes.Buffer
	fixed := time.Unix(100, 0)
	h, ch := NewTimingHandler(1, func() time.Time { return fixed }, &errBuf)
	h.OnPosts([]string{"one"})
	h.OnPosts([]string{"two"})
	if got := <-ch; !got.Equal(fixed) {
		t.Fatalf("timestamp = %v, want %v", got, fixed)
	}
	h.OnWarning("slow frame")
	h.OnExit(LiveExit{Kind: LiveExitStopped})
	h.OnExit(LiveExit{Kind: LiveExitFailed, Detail: "oom"})

	wantErr := "warning: slow frame\nexit: Failed(oom)\n"
	if errBuf.String() != wantErr {
		t.Fatalf("stderr = %q, want %q", errBuf.String(), wantErr)
	}
}

func TestSummarizeLatenciesAndFormatReport(t *testing.T) {
	// Empty slice returns ErrNoSamples.
	if _, err := SummarizeLatencies(nil); !errors.Is(err, ErrNoSamples) {
		t.Fatalf("SummarizeLatencies(nil) err = %v, want ErrNoSamples", err)
	}

	// Build 100 descending samples to confirm sorting does not mutate input.
	samples := make([]time.Duration, 100)
	for i := 0; i < 100; i++ {
		samples[i] = time.Duration(100-i) * time.Microsecond
	}
	stats, err := SummarizeLatencies(samples)
	if err != nil {
		t.Fatalf("SummarizeLatencies error: %v", err)
	}
	if samples[0] != 100*time.Microsecond {
		t.Fatalf("input slice was mutated: samples[0] = %v", samples[0])
	}
	if stats.Count != 100 || stats.P50 != 51*time.Microsecond || stats.P99 != 100*time.Microsecond || stats.Max != 100*time.Microsecond {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	wantMean := time.Duration(5050) * time.Microsecond / 100
	if stats.Mean != wantMean {
		t.Fatalf("Mean = %v, want %v", stats.Mean, wantMean)
	}

	report := FormatReport("echo", stats)
	if !strings.Contains(report, "echo: mean ") || !strings.Contains(report, "(100 runs)") {
		t.Fatalf("unexpected report: %q", report)
	}
}

func TestMetricParsersAndOSMetrics(t *testing.T) {
	// Valid /proc/self/stat line with parentheses inside comm name.
	statLine := "42 (my (app) proc) S 1 2 3 4 5 6 7 8 9 10 150 50 0 0 20 0"
	secs, ok := ParseProcStatCPUSeconds(statLine)
	if !ok || math.Abs(secs-2.0) > 1e-9 {
		t.Fatalf("ParseProcStatCPUSeconds = (%v, %v), want (2.0, true)", secs, ok)
	}
	if _, ok := ParseProcStatCPUSeconds("no parens"); ok {
		t.Fatal("expected false for missing closing paren")
	}
	if _, ok := ParseProcStatCPUSeconds("1 (a) S 1 2"); ok {
		t.Fatal("expected false for truncated stat fields")
	}

	// Test ps cputime formats.
	cpuCases := []struct {
		in   string
		want float64
	}{
		{"", 0},
		{"  12.50 \n", 12.5},
		{"02:05.25", 125.25},
		{"01:02:03.50", 3723.5},
		{"bad:10", 10},
	}
	for _, tc := range cpuCases {
		if got := ParsePSCpuTime(tc.in); math.Abs(got-tc.want) > 1e-9 {
			t.Fatalf("ParsePSCpuTime(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}

	// Test ps rss parsing.
	if got := ParsePSRSSKB("  45120 \n"); got != 45120 {
		t.Fatalf("ParsePSRSSKB valid = %d, want 45120", got)
	}
	if got := ParsePSRSSKB("not-a-number"); got != 0 {
		t.Fatalf("ParsePSRSSKB invalid = %d, want 0", got)
	}

	// Smoke-test live OSMetrics against the current test process.
	var osMetrics OSMetrics
	if osMetrics.CPUSeconds() < 0 {
		t.Fatal("expected non-negative CPUSeconds")
	}
	if osMetrics.RSSKB() == 0 {
		t.Fatal("expected positive RSSKB for running test process")
	}
}

func TestLocalCompilerAndRuntime(t *testing.T) {
	// Unsupported script returns ErrUnsupportedScript.
	if _, err := LocalCompiler("console.log(1)", DefaultInputGlobal); !errors.Is(err, ErrUnsupportedScript) {
		t.Fatalf("expected ErrUnsupportedScript, got %v", err)
	}

	// Frames program rejects invalid input JSON.
	framesProg, err := LocalCompiler(FramesScript, DefaultInputGlobal)
	if err != nil {
		t.Fatalf("LocalCompiler(FramesScript) error: %v", err)
	}
	if _, err := framesProg.StartLive("{bad", nil, LiveOptions{}); err == nil {
		t.Fatal("expected error for invalid frames input JSON")
	}

	// Verify frame rendering, non-frame skipping, pause, and idempotent stop.
	h := newCaptureHandler()
	run, err := framesProg.StartLive(`{"dots":4}`, h, LiveOptions{})
	if err != nil {
		t.Fatalf("StartLive frames error: %v", err)
	}
	if err := run.Deliver(`{"type":"other"}`); err != nil {
		t.Fatalf("Deliver non-frame error: %v", err)
	}
	if err := run.Deliver(`{"type":"frame","frame":{"id":"c","t":0,"dt":0.0167,"width":360,"height":160,"scale":3,"pointer":null,"dark":true}}`); err != nil {
		t.Fatalf("Deliver frame error: %v", err)
	}
	select {
	case <-h.ready:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for frame posts")
	}

	h.mu.Lock()
	if len(h.posts) != 1 || len(h.posts[0]) != 2 {
		h.mu.Unlock()
		t.Fatalf("unexpected frame posts: %+v", h.posts)
	}
	drawJSON := h.posts[0][0]
	frameDone := h.posts[0][1]
	h.mu.Unlock()

	if frameDone != `{"type":"frame"}` {
		t.Fatalf("second post = %q, want frame marker", frameDone)
	}
	var drawPayload struct {
		Type     string `json:"type"`
		ID       string `json:"id"`
		Commands []any  `json:"commands"`
	}
	if err := json.Unmarshal([]byte(drawJSON), &drawPayload); err != nil {
		t.Fatalf("unmarshal draw payload: %v", err)
	}
	if drawPayload.Type != "draw" || drawPayload.ID != "c" || len(drawPayload.Commands) != 5 {
		t.Fatalf("unexpected draw payload: %+v", drawPayload)
	}

	// Pause suppresses further deliveries; Stop closes cleanly and rejects later calls.
	if err := run.Pause(); err != nil {
		t.Fatalf("Pause error: %v", err)
	}
	if err := run.Deliver(`{"type":"frame","frame":{"t":1,"width":10,"height":10}}`); err != nil {
		t.Fatalf("Deliver while paused error: %v", err)
	}
	run.Stop()
	run.Stop()
	if err := run.Deliver("{}"); !errors.Is(err, ErrRunStopped) {
		t.Fatalf("Deliver after Stop err = %v, want ErrRunStopped", err)
	}
	if err := run.Pause(); !errors.Is(err, ErrRunStopped) {
		t.Fatalf("Pause after Stop err = %v, want ErrRunStopped", err)
	}
	h.mu.Lock()
	if len(h.exits) != 1 || h.exits[0].Kind != LiveExitStopped {
		h.mu.Unlock()
		t.Fatalf("unexpected exits: %+v", h.exits)
	}
	h.mu.Unlock()
}

func TestRunAllEndToEndAndDefaults(t *testing.T) {
	// Confirm DefaultConfig matches expected benchmark constants.
	def := DefaultConfig()
	if def.WakeIterations != 2000 || def.FrameCount != 600 || def.FrameDots != 48 || def.IdleRuns != 100 {
		t.Fatalf("unexpected DefaultConfig: %+v", def)
	}

	// Run all three phases deterministically with fake clock and metrics.
	clock := &fakeClock{cur: time.Unix(1000, 0), step: time.Millisecond}
	metrics := &fakeMetrics{
		cpuSamples: []float64{1.0, 1.5, 1.5, 1.52},
		rssSamples: []uint64{10000, 10500},
	}
	var outBuf, errBuf bytes.Buffer
	cfg := Config{
		WakeIterations:    5,
		WakeInterval:      10 * time.Microsecond,
		ReceiveTimeout:    time.Second,
		FrameCount:        5,
		FrameRateHz:       60.0,
		FrameDeltaSeconds: DefaultFrameDeltaSeconds,
		FrameWidth:        DefaultFrameWidth,
		FrameHeight:       DefaultFrameHeight,
		FrameScale:        DefaultFrameScale,
		FrameDots:         8,
		PauseDuration:     2 * time.Second,
		IdleRuns:          5,
		IdleBeforeDelay:   time.Millisecond,
		IdleAfterDelay:    time.Millisecond,
		Metrics:           metrics,
		Now:               clock.Now,
		Sleep:             clock.Sleep,
		Out:               &outBuf,
		ErrOut:            &errBuf,
	}

	summary, err := RunAll(cfg, LocalCompiler)
	if err != nil {
		t.Fatalf("RunAll error: %v", err)
	}
	if summary.WakeStats.Count != 5 {
		t.Fatalf("WakeStats.Count = %d, want 5", summary.WakeStats.Count)
	}
	if summary.FrameResult.Stats.Count != 5 {
		t.Fatalf("FrameResult.Stats.Count = %d, want 5", summary.FrameResult.Stats.Count)
	}
	if math.Abs(summary.FrameResult.CPUSeconds-0.5) > 1e-9 {
		t.Fatalf("CPUSeconds = %v, want 0.5", summary.FrameResult.CPUSeconds)
	}
	if math.Abs(summary.FrameResult.PausedCPU-0.02) > 1e-9 {
		t.Fatalf("PausedCPU = %v, want 0.02", summary.FrameResult.PausedCPU)
	}
	if summary.IdleKBPerRun != 100 {
		t.Fatalf("IdleKBPerRun = %d, want 100", summary.IdleKBPerRun)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("unexpected stderr output: %q", errBuf.String())
	}

	out := outBuf.String()
	for _, want := range []string{
		"wake to post (deliver -> receive -> post -> on_posts):",
		"60 fps frame (deliver -> 50 commands posted):",
		"60 fps:",
		"paused: 20 ms of CPU over 2 s",
		"idle live run: 100 KB resident each (5 runs waiting in receive)",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

func TestBenchmarkErrorPaths(t *testing.T) {
	// Configure a fast base config for exercising error paths.
	var out bytes.Buffer
	baseCfg := Config{
		WakeIterations: 1,
		FrameCount:     1,
		IdleRuns:       1,
		ReceiveTimeout: 15 * time.Millisecond,
		Metrics:        &fakeMetrics{rssSamples: []uint64{500, 400}},
		Sleep:          func(time.Duration) {},
		Out:            &out,
		ErrOut:         &out,
	}

	// Nil compiler is rejected by all entrypoints.
	if _, err := RunWakeToPost(baseCfg, nil); !errors.Is(err, ErrNilCompiler) {
		t.Fatalf("RunWakeToPost nil compiler = %v", err)
	}
	if _, err := RunFrameLoop(baseCfg, nil); !errors.Is(err, ErrNilCompiler) {
		t.Fatalf("RunFrameLoop nil compiler = %v", err)
	}
	if _, err := RunIdleMemory(baseCfg, nil); !errors.Is(err, ErrNilCompiler) {
		t.Fatalf("RunIdleMemory nil compiler = %v", err)
	}

	// Compile error propagation.
	boom := errors.New("boom")
	failCompile := func(string, string) (Program, error) { return nil, boom }
	if _, err := RunAll(baseCfg, failCompile); !errors.Is(err, boom) {
		t.Fatalf("RunAll compile err = %v, want boom", err)
	}

	// Post timeout when stub run never calls OnPosts.
	silentCompile := func(string, string) (Program, error) {
		return &stubProgram{run: &stubRun{}}, nil
	}
	if _, err := RunWakeToPost(baseCfg, silentCompile); !errors.Is(err, ErrPostTimeout) {
		t.Fatalf("RunWakeToPost timeout err = %v, want ErrPostTimeout", err)
	}
	if _, err := RunFrameLoop(baseCfg, silentCompile); !errors.Is(err, ErrPostTimeout) {
		t.Fatalf("RunFrameLoop timeout err = %v, want ErrPostTimeout", err)
	}

	// Deliver and StartLive error propagation.
	deliverFail := func(string, string) (Program, error) {
		return &stubProgram{run: &stubRun{deliverErr: boom}}, nil
	}
	if _, err := RunWakeToPost(baseCfg, deliverFail); !errors.Is(err, boom) {
		t.Fatalf("RunWakeToPost deliver err = %v, want boom", err)
	}
	if _, err := RunFrameLoop(baseCfg, deliverFail); !errors.Is(err, boom) {
		t.Fatalf("RunFrameLoop deliver err = %v, want boom", err)
	}

	startFail := func(string, string) (Program, error) {
		return &stubProgram{startErr: boom}, nil
	}
	if _, err := RunWakeToPost(baseCfg, startFail); !errors.Is(err, boom) {
		t.Fatalf("RunWakeToPost start err = %v, want boom", err)
	}
	if _, err := RunFrameLoop(baseCfg, startFail); !errors.Is(err, boom) {
		t.Fatalf("RunFrameLoop start err = %v, want boom", err)
	}
	if _, err := RunIdleMemory(baseCfg, startFail); !errors.Is(err, boom) {
		t.Fatalf("RunIdleMemory start err = %v, want boom", err)
	}

	// IdleRuns <= 0 returns an error; saturating RSS (after < before) returns 0.
	zeroIdle := baseCfg
	zeroIdle.IdleRuns = 0
	if _, err := RunIdleMemory(zeroIdle, LocalCompiler); err == nil {
		t.Fatal("expected error for IdleRuns == 0")
	}
	perRun, err := RunIdleMemory(baseCfg, LocalCompiler)
	if err != nil || perRun != 0 {
		t.Fatalf("saturating RunIdleMemory = (%d, %v), want (0, nil)", perRun, err)
	}

	// Zero-iteration configs return ErrNoSamples and normalized fills zero hooks.
	zeroCfg := Config{}.normalized()
	if zeroCfg.InputGlobal != DefaultInputGlobal || zeroCfg.ReceiveTimeout != DefaultReceiveTimeout || zeroCfg.FrameRateHz != DefaultFrameRateHz {
		t.Fatalf("normalized config did not populate defaults: %+v", zeroCfg)
	}
	if _, err := RunWakeToPost(Config{Out: &out, ErrOut: &out}, LocalCompiler); !errors.Is(err, ErrNoSamples) {
		t.Fatalf("RunWakeToPost zero iterations = %v, want ErrNoSamples", err)
	}
	if _, err := RunFrameLoop(Config{Out: &out, ErrOut: &out}, LocalCompiler); !errors.Is(err, ErrNoSamples) {
		t.Fatalf("RunFrameLoop zero frames = %v, want ErrNoSamples", err)
	}

	// Pause failure inside RunFrameLoop propagates cleanly.
	pauseFailCompile := func(source, global string) (Program, error) {
		if strings.TrimSpace(source) == strings.TrimSpace(EchoScript) {
			return LocalCompiler(source, global)
		}
		return &pauseFailProgram{err: boom}, nil
	}
	if _, err := RunAll(baseCfg, pauseFailCompile); !errors.Is(err, boom) {
		t.Fatalf("RunAll pause fail = %v, want boom", err)
	}
}

type pauseFailProgram struct{ err error }

func (p *pauseFailProgram) StartLive(_ string, h LiveHandler, _ LiveOptions) (LiveRun, error) {
	return &pauseFailRun{handler: h, err: p.err}, nil
}

type pauseFailRun struct {
	handler LiveHandler
	err     error
}

func (r *pauseFailRun) Deliver(msg string) error {
	r.handler.OnPosts([]string{msg})
	return nil
}
func (r *pauseFailRun) Pause() error { return r.err }
func (r *pauseFailRun) Stop()        {}

// assertFrameCommands verifies the exact draw commands produced for a frame at time t.
func assertFrameCommands(t *testing.T, commands []any, frameT, width, height float64, dots int) {
	// Check total command count before validating each element.
	t.Helper()
	if len(commands) != dots+1 {
		t.Fatalf("len(commands) = %d, want %d", len(commands), dots+1)
	}

	// Verify the background rect command exactly.
	rect, ok := commands[0].([]any)
	if !ok || len(rect) != 6 {
		t.Fatalf("rect command = %#v, want 6-element array", commands[0])
	}
	if rect[0] != "rect" || rect[1] != 0.0 || rect[2] != 0.0 || rect[3] != width || rect[4] != height {
		t.Fatalf("rect command = %#v, want [rect 0 0 %v %v {fill:bg}]", rect, width, height)
	}
	rectStyle, ok := rect[5].(map[string]any)
	if !ok || len(rectStyle) != 1 || rectStyle["fill"] != "bg" {
		t.Fatalf("rect style = %#v, want {fill: bg}", rect[5])
	}

	// Verify each circle's center, radius, and alternating fill.
	for i := 0; i < dots; i++ {
		circle, ok := commands[i+1].([]any)
		if !ok || len(circle) != 5 {
			t.Fatalf("circle %d = %#v, want 5-element array", i, commands[i+1])
		}
		if circle[0] != "circle" {
			t.Fatalf("circle %d name = %v, want circle", i, circle[0])
		}
		angle := frameT*2 + (float64(i)*math.Pi*2)/float64(dots)
		wantX := 180 + math.Cos(angle)*60
		wantY := 80 + math.Sin(angle)*40
		gotX, okX := circle[1].(float64)
		gotY, okY := circle[2].(float64)
		if !okX || !okY || math.Abs(gotX-wantX) > 1e-9 || math.Abs(gotY-wantY) > 1e-9 {
			t.Fatalf("circle %d center = (%v, %v), want (%v, %v)", i, circle[1], circle[2], wantX, wantY)
		}
		if wantR := float64(4 + (i % 3)); circle[3] != wantR {
			t.Fatalf("circle %d radius = %v, want %v", i, circle[3], wantR)
		}
		wantFill := "#ff8800"
		if i%2 != 0 {
			wantFill = "accent"
		}
		style, ok := circle[4].(map[string]any)
		if !ok || len(style) != 1 || style["fill"] != wantFill {
			t.Fatalf("circle %d style = %#v, want {fill: %s}", i, circle[4], wantFill)
		}
	}
}

func decodeDrawPayload(t *testing.T, drawJSON string) []any {
	// Unmarshal the draw message and verify its type and canvas ID.
	t.Helper()
	var payload struct {
		Type     string `json:"type"`
		ID       string `json:"id"`
		Commands []any  `json:"commands"`
	}
	if err := json.Unmarshal([]byte(drawJSON), &payload); err != nil {
		t.Fatalf("unmarshal draw payload: %v", err)
	}
	if payload.Type != "draw" || payload.ID != "c" {
		t.Fatalf("unexpected draw payload header: %+v", payload)
	}
	return payload.Commands
}

func TestRenderFramePostsExactCommands(t *testing.T) {
	// Non-frame and malformed messages are skipped.
	if _, ok := renderFramePosts(`{"type":"other"}`, 3); ok {
		t.Fatal("expected non-frame message to be skipped")
	}
	if _, ok := renderFramePosts(`{bad`, 3); ok {
		t.Fatal("expected malformed message to be skipped")
	}

	// Several dots cover radius modulo and fill alternation with a non-zero time.
	for _, dots := range []int{1, 2, 3, 6, 7} {
		posts, ok := renderFramePosts(`{"type":"frame","frame":{"t":0.75,"width":360,"height":160}}`, dots)
		if !ok || len(posts) != 2 {
			t.Fatalf("renderFramePosts(dots=%d) = (%v, %v)", dots, posts, ok)
		}
		if posts[1] != `{"type":"frame"}` {
			t.Fatalf("second post = %q, want frame marker", posts[1])
		}
		assertFrameCommands(t, decodeDrawPayload(t, posts[0]), 0.75, 360, 160, dots)
	}

	// Zero and negative dots render only the background rect without panicking.
	for _, dots := range []int{0, -1, -50} {
		posts, ok := renderFramePosts(`{"type":"frame","frame":{"t":1,"width":360,"height":160}}`, dots)
		if !ok || len(posts) != 2 {
			t.Fatalf("renderFramePosts(dots=%d) = (%v, %v)", dots, posts, ok)
		}
		assertFrameCommands(t, decodeDrawPayload(t, posts[0]), 1, 360, 160, 0)
	}
}

func TestLocalRunExactFrameCommands(t *testing.T) {
	// Start a frames run, deliver one frame, and verify exact draw commands.
	prog, err := LocalCompiler(FramesScript, DefaultInputGlobal)
	if err != nil {
		t.Fatalf("LocalCompiler error: %v", err)
	}
	h := newCaptureHandler()
	run, err := prog.StartLive(`{"dots":5}`, h, LiveOptions{})
	if err != nil {
		t.Fatalf("StartLive error: %v", err)
	}
	defer run.Stop()

	// Deliver a single frame and validate the emitted draw commands.
	if err := run.Deliver(`{"type":"frame","frame":{"t":0.3,"width":360,"height":160}}`); err != nil {
		t.Fatalf("Deliver error: %v", err)
	}
	select {
	case <-h.ready:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for frame posts")
	}
	h.mu.Lock()
	posts := h.posts
	h.mu.Unlock()
	if len(posts) != 1 || len(posts[0]) != 2 {
		t.Fatalf("unexpected posts: %+v", posts)
	}
	assertFrameCommands(t, decodeDrawPayload(t, posts[0][0]), 0.3, 360, 160, 5)
}

func TestLocalRunNegativeDots(t *testing.T) {
	prog, err := LocalCompiler(FramesScript, DefaultInputGlobal)
	if err != nil {
		t.Fatalf("LocalCompiler error: %v", err)
	}
	h := newCaptureHandler()
	run, err := prog.StartLive(`{"dots":-3}`, h, LiveOptions{})
	if err != nil {
		t.Fatalf("StartLive error: %v", err)
	}
	defer run.Stop()
	if lr, ok := run.(*localRun); !ok || lr.dots != 0 {
		t.Fatalf("negative dots not clamped: %#v", run)
	}
	if err := run.Deliver(`{"type":"frame","frame":{"t":0,"width":360,"height":160}}`); err != nil {
		t.Fatalf("Deliver error: %v", err)
	}
	select {
	case <-h.ready:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for frame posts")
	}
	h.mu.Lock()
	posts := h.posts
	h.mu.Unlock()
	assertFrameCommands(t, decodeDrawPayload(t, posts[0][0]), 0, 360, 160, 0)
}

func TestLocalRunNilHandler(t *testing.T) {
	// Both echo and frames runs tolerate a nil handler across Deliver and Stop.
	for _, src := range []string{EchoScript, FramesScript} {
		prog, err := LocalCompiler(src, DefaultInputGlobal)
		if err != nil {
			t.Fatalf("LocalCompiler error: %v", err)
		}
		run, err := prog.StartLive(`{"dots":3}`, nil, LiveOptions{})
		if err != nil {
			t.Fatalf("StartLive error: %v", err)
		}
		for i := 0; i < inboxBufferSize*2; i++ {
			if err := run.Deliver(`{"type":"frame","frame":{"t":0,"width":360,"height":160}}`); err != nil {
				t.Fatalf("Deliver with nil handler error: %v", err)
			}
		}
		run.Stop()
		run.Stop()
		if err := run.Deliver("{}"); !errors.Is(err, ErrRunStopped) {
			t.Fatalf("Deliver after Stop err = %v, want ErrRunStopped", err)
		}
	}
}

func TestRunErrorPropagation(t *testing.T) {
	var out bytes.Buffer
	baseCfg := Config{
		WakeIterations: 1,
		FrameCount:     1,
		FrameDots:      2,
		IdleRuns:       1,
		ReceiveTimeout: time.Second,
		Metrics:        &fakeMetrics{},
		Sleep:          func(time.Duration) {},
		Out:            &out,
		ErrOut:         &out,
	}

	// Compile errors propagate from RunFrameLoop and RunIdleMemory individually.
	boom := errors.New("boom")
	failCompile := func(string, string) (Program, error) { return nil, boom }
	if _, err := RunFrameLoop(baseCfg, failCompile); !errors.Is(err, boom) {
		t.Fatalf("RunFrameLoop compile err = %v, want boom", err)
	}
	if _, err := RunIdleMemory(baseCfg, failCompile); !errors.Is(err, boom) {
		t.Fatalf("RunIdleMemory compile err = %v, want boom", err)
	}

	// RunAll propagates a RunIdleMemory failure after the earlier phases succeed.
	zeroIdle := baseCfg
	zeroIdle.IdleRuns = 0
	summary, err := RunAll(zeroIdle, LocalCompiler)
	if err == nil || !strings.Contains(err.Error(), "idle runs must be positive") {
		t.Fatalf("RunAll zero idle err = %v, want idle runs error", err)
	}
	if summary != (Summary{}) {
		t.Fatalf("RunAll summary on error = %+v, want zero value", summary)
	}

	// RunAll propagates an idle-phase compile error only once earlier phases pass.
	idleOnlyFail := 0
	idleFailCompile := func(source, global string) (Program, error) {
		if strings.TrimSpace(source) == strings.TrimSpace(FramesScript) {
			idleOnlyFail++
			if idleOnlyFail > 1 {
				return nil, boom
			}
		}
		return LocalCompiler(source, global)
	}
	if _, err := RunAll(baseCfg, idleFailCompile); !errors.Is(err, boom) || !strings.Contains(err.Error(), "compile idle program") {
		t.Fatalf("RunAll idle compile err = %v, want wrapped boom", err)
	}
}
