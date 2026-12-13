package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/core"
	"github.com/aperturerobotics/isojs/mobile"
)

// ---------- helpers ----------

// syncBuffer is a bytes.Buffer safe for writes from run goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// fakeMetrics returns scripted samples, repeating the last one when they run out.
type fakeMetrics struct {
	mu  sync.Mutex
	cpu []float64
	rss []uint64
}

func (f *fakeMetrics) CPUSeconds() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	v := f.cpu[0]
	if len(f.cpu) > 1 {
		f.cpu = f.cpu[1:]
	}
	return v
}

func (f *fakeMetrics) RSSKB() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	v := f.rss[0]
	if len(f.rss) > 1 {
		f.rss = f.rss[1:]
	}
	return v
}

// fastConfig is a quick benchmark with scripted metrics.
func fastConfig(out, errOut io.Writer, metrics processMetrics) config {
	return config{
		WakeIterations:  20,
		WakeInterval:    50 * time.Microsecond,
		ReceiveTimeout:  5 * time.Second,
		FrameCount:      12,
		FrameRateHz:     600,
		FrameDots:       defaultFrameDots,
		PauseDuration:   5 * time.Millisecond,
		IdleBeforeDelay: time.Millisecond,
		IdleAfterDelay:  5 * time.Millisecond,
		IdleRuns:        4,
		EchoSource:      echoScript,
		FramesSource:    framesScript,
		Out:             out,
		ErrOut:          errOut,
		Metrics:         metrics,
	}
}

// fakeRun scripts the host functions a live run gives its program.
type fakeRun struct {
	input    core.HostValue
	messages []core.HostValue
	posts    []core.HostValue
	postErr  error
}

var errFakeInterrupted = core.Failure{Kind: "Interrupted", Message: "the live run was interrupted"}

func (f *fakeRun) globals() []core.NamedGlobal {
	return []core.NamedGlobal{
		{Name: inputGlobal, Value: core.FunctionValue(func([]core.HostValue, *core.CallContext) (core.HostValue, error) {
			return f.input, nil
		})},
		{Name: "__host", Value: core.ObjectValue(
			core.HostField{Key: "receive", Value: core.FunctionValue(func([]core.HostValue, *core.CallContext) (core.HostValue, error) {
				if len(f.messages) == 0 {
					return core.Undefined(), errFakeInterrupted
				}
				m := f.messages[0]
				f.messages = f.messages[1:]
				return m, nil
			})},
			core.HostField{Key: "post", Value: core.FunctionValue(func(args []core.HostValue, _ *core.CallContext) (core.HostValue, error) {
				if f.postErr != nil {
					return core.Undefined(), f.postErr
				}
				f.posts = append(f.posts, args[0])
				return core.Undefined(), nil
			})},
		)},
	}
}

// execute runs source on a liveEngine against the fake host.
func (f *fakeRun) execute(t *testing.T, source string) core.Outcome {
	t.Helper()
	engine := newLiveEngine(core.DefaultEngine())
	compiled, diag := engine.Compile(source)
	if diag != nil {
		t.Fatalf("compile: %v", diag)
	}
	return engine.Execute(compiled, core.ExecuteConfig{Globals: f.globals()})
}

// parseJSON parses a JSON text into a HostValue the way the live run delivers it.
func parseJSON(t *testing.T, text string) core.HostValue {
	t.Helper()
	v, err := mobile.ParseInput(text)
	if err != nil {
		t.Fatalf("parse %s: %v", text, err)
	}
	return v
}

// toJSON decodes a HostValue into plain Go values.
func toJSON(t *testing.T, v core.HostValue) any {
	t.Helper()
	var out any
	if err := json.Unmarshal([]byte(core.Data{Value: v}.ToJSONString()), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

// checkDraw verifies a draw post against the program's math for time t.
func checkDraw(t *testing.T, draw any, frameT float64, dots int) {
	t.Helper()
	msg, ok := draw.(map[string]any)
	if !ok || msg["type"] != "draw" || msg["id"] != "c" {
		t.Fatalf("draw post = %v", draw)
	}
	commands := msg["commands"].([]any)
	if len(commands) != dots+1 {
		t.Fatalf("commands = %d, want %d", len(commands), dots+1)
	}
	rect := commands[0].([]any)
	if rect[0] != "rect" || rect[1] != 0.0 || rect[2] != 0.0 || rect[3] != 360.0 || rect[4] != 160.0 ||
		rect[5].(map[string]any)["fill"] != "bg" {
		t.Fatalf("rect = %v", rect)
	}
	for i := 0; i < dots; i++ {
		c := commands[i+1].([]any)
		a := frameT*2 + (float64(i)*2*math.Pi)/float64(dots)
		wantX, wantY := 180+math.Cos(a)*60, 80+math.Sin(a)*40
		wantR := float64(4 + i%3)
		wantFill := "#ff8800"
		if i%2 != 0 {
			wantFill = "accent"
		}
		if c[0] != "circle" || math.Abs(c[1].(float64)-wantX) > 1e-9 || math.Abs(c[2].(float64)-wantY) > 1e-9 ||
			c[3] != wantR || c[4].(map[string]any)["fill"] != wantFill {
			t.Fatalf("circle %d = %v, want (%v, %v, %v, %s)", i, c, wantX, wantY, wantR, wantFill)
		}
	}
}

// ---------- timingHandler ----------

func TestTimingHandlerOnPostsSendsNow(t *testing.T) {
	posts := make(chan time.Time, 1)
	h := newTimingHandler(posts, io.Discard)
	fixed := time.Unix(1700000000, 0)
	h.now = func() time.Time { return fixed }
	h.OnPosts("[1]")
	select {
	case got := <-posts:
		if !got.Equal(fixed) {
			t.Fatalf("got %v, want %v", got, fixed)
		}
	default:
		t.Fatal("no timestamp sent")
	}
}

func TestTimingHandlerOnPostsNeverBlocks(t *testing.T) {
	posts := make(chan time.Time, 1)
	h := newTimingHandler(posts, io.Discard)
	done := make(chan struct{})
	go func() {
		for i := 0; i < 10; i++ {
			h.OnPosts("[]")
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("OnPosts blocked on a full channel")
	}
	if len(posts) != 1 {
		t.Fatalf("buffered %d timestamps, want 1", len(posts))
	}
	// An unbuffered channel with no reader drops too.
	newTimingHandler(make(chan time.Time), io.Discard).OnPosts("[]")
}

func TestTimingHandlerNoOps(t *testing.T) {
	posts := make(chan time.Time, 1)
	var errOut bytes.Buffer
	h := newTimingHandler(posts, &errOut)
	key := "canvas"
	h.OnPostsBytes([]byte{1, 2, 3})
	h.OnGpuCanvas(&key, mobile.LiveCanvasState(true))
	h.OnGpuCanvas(nil, mobile.UnavailableCanvasState("none"))
	if len(posts) != 0 || errOut.Len() != 0 {
		t.Fatalf("no-ops had effects: %d posts, %q", len(posts), errOut.String())
	}
}

func TestTimingHandlerOnWarning(t *testing.T) {
	var errOut bytes.Buffer
	newTimingHandler(nil, &errOut).OnWarning("fetch denied")
	if got := errOut.String(); got != "warning: fetch denied\n" {
		t.Fatalf("got %q", got)
	}
}

func TestTimingHandlerOnExit(t *testing.T) {
	failure := &mobile.IsoJSError{Kind: mobile.ErrorRuntime, RuntimeKind: "TypeError", ReasonText: "boom"}
	tests := []struct {
		name string
		exit mobile.LiveExit
		err  *mobile.IsoJSError
		want string
	}{
		{"interrupted", mobile.LiveExitInterrupted, nil, ""},
		{"interrupted with error", mobile.LiveExitInterrupted, failure, ""},
		{"completed", mobile.LiveExitCompleted, nil, "exit: completed\n"},
		{"failed", mobile.LiveExitFailed, failure, "exit: failed: TypeError: boom\n"},
		{"failed without error", mobile.LiveExitFailed, nil, "exit: failed\n"},
		{"unknown", mobile.LiveExit(42), nil, "exit: unknown(42)\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var errOut bytes.Buffer
			newTimingHandler(nil, &errOut).OnExit(tt.exit, tt.err)
			if got := errOut.String(); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLiveExitName(t *testing.T) {
	if liveExitName(mobile.LiveExitInterrupted) != "interrupted" {
		t.Fatal("interrupted misnamed")
	}
}

func TestLockedWriterConcurrent(t *testing.T) {
	var buf bytes.Buffer
	w := &lockedWriter{w: &buf}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				fmt.Fprint(w, "x")
			}
		}()
	}
	wg.Wait()
	if buf.Len() != 800 {
		t.Fatalf("wrote %d bytes, want 800", buf.Len())
	}
}

// ---------- liveEngine ----------

func TestEngineEchoPostsEveryMessage(t *testing.T) {
	f := &fakeRun{messages: []core.HostValue{
		parseJSON(t, `{"i":0}`), parseJSON(t, `{"i":1}`), core.StringValue("hi"),
	}}
	out := f.execute(t, echoScript)
	if out.Diagnostic == nil || out.Diagnostic.RuntimeKind != "Interrupted" {
		t.Fatalf("diagnostic = %+v, want the interruption", out.Diagnostic)
	}
	if len(f.posts) != 3 {
		t.Fatalf("posts = %d, want 3", len(f.posts))
	}
	for i, want := range []string{`{"i":0}`, `{"i":1}`, `"hi"`} {
		if got := (core.Data{Value: f.posts[i]}).ToJSONString(); got != want {
			t.Fatalf("post %d = %s, want %s", i, got, want)
		}
	}
}

func TestEngineEchoPostError(t *testing.T) {
	f := &fakeRun{messages: []core.HostValue{core.Null()}, postErr: errors.New("post refused")}
	out := f.execute(t, echoScript)
	if out.Diagnostic == nil || out.Diagnostic.Message != "post refused" || out.Diagnostic.RuntimeKind != "Error" {
		t.Fatalf("diagnostic = %+v", out.Diagnostic)
	}
}

func TestEngineFramesDrawsCommands(t *testing.T) {
	const dots = 48
	const frameT = 0.75
	f := &fakeRun{
		input:    parseJSON(t, framesInput(dots)),
		messages: []core.HostValue{parseJSON(t, frameMessage(frameT))},
	}
	out := f.execute(t, framesScript)
	if out.Diagnostic == nil || out.Diagnostic.RuntimeKind != "Interrupted" {
		t.Fatalf("diagnostic = %+v", out.Diagnostic)
	}
	if len(f.posts) != 2 {
		t.Fatalf("posts = %d, want 2", len(f.posts))
	}
	checkDraw(t, toJSON(t, f.posts[0]), frameT, dots)
	if got := (core.Data{Value: f.posts[1]}).ToJSONString(); got != `{"type":"frame"}` {
		t.Fatalf("frame post = %s", got)
	}
}

func TestEngineFramesSkipsOtherMessages(t *testing.T) {
	f := &fakeRun{
		input: parseJSON(t, framesInput(3)),
		messages: []core.HostValue{
			parseJSON(t, `{"type":"resumed","pausedMs":5}`),
			parseJSON(t, `{"i":1}`),
			parseJSON(t, `{"type":1}`),
			parseJSON(t, frameMessage(0)),
		},
	}
	f.execute(t, framesScript)
	if len(f.posts) != 2 {
		t.Fatalf("posts = %d, want one draw and one frame", len(f.posts))
	}
	checkDraw(t, toJSON(t, f.posts[0]), 0, 3)
}

func TestEngineFramesWithoutDots(t *testing.T) {
	f := &fakeRun{input: parseJSON(t, `{}`), messages: []core.HostValue{parseJSON(t, frameMessage(0))}}
	f.execute(t, framesScript)
	checkDraw(t, toJSON(t, f.posts[0]), 0, 0)
}

func TestEngineFramesTypeErrors(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		messages []string
	}{
		{"null input", "null", nil},
		{"null message", framesInput(2), []string{"null"}},
		{"frame without frame", framesInput(2), []string{`{"type":"frame"}`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeRun{input: parseJSON(t, tt.input)}
			for _, m := range tt.messages {
				f.messages = append(f.messages, parseJSON(t, m))
			}
			out := f.execute(t, framesScript)
			if out.Diagnostic == nil || out.Diagnostic.RuntimeKind != "TypeError" ||
				out.Diagnostic.Kind != core.DiagnosticRuntime {
				t.Fatalf("diagnostic = %+v, want a TypeError", out.Diagnostic)
			}
			if len(f.posts) != 0 {
				t.Fatalf("posted %d", len(f.posts))
			}
		})
	}
}

func TestEngineFramesPostError(t *testing.T) {
	f := &fakeRun{
		input:    parseJSON(t, framesInput(1)),
		messages: []core.HostValue{parseJSON(t, frameMessage(0))},
		postErr:  core.Failure{Kind: "RangeError", Message: "too big"},
	}
	out := f.execute(t, framesScript)
	if out.Diagnostic == nil || out.Diagnostic.RuntimeKind != "RangeError" || out.Diagnostic.Message != "too big" {
		t.Fatalf("diagnostic = %+v", out.Diagnostic)
	}
}

func TestEngineMissingHost(t *testing.T) {
	engine := newLiveEngine(core.DefaultEngine())
	compiled, _ := engine.Compile(echoScript)
	out := engine.Execute(compiled, core.ExecuteConfig{})
	if out.Diagnostic == nil || out.Diagnostic.RuntimeKind != "TypeError" ||
		!strings.Contains(out.Diagnostic.Message, "__host.receive is not a function") {
		t.Fatalf("diagnostic = %+v", out.Diagnostic)
	}
	compiled, _ = engine.Compile(framesScript)
	out = engine.Execute(compiled, core.ExecuteConfig{})
	if out.Diagnostic == nil || !strings.Contains(out.Diagnostic.Message, "__input is not a function") {
		t.Fatalf("diagnostic = %+v", out.Diagnostic)
	}
}

func TestEngineUnknownSourceFallsBack(t *testing.T) {
	engine := newLiveEngine(core.DefaultEngine())
	compiled, diag := engine.Compile("null")
	if diag != nil {
		t.Fatalf("compile: %v", diag)
	}
	if compiled.Source != "null" {
		t.Fatalf("source = %q", compiled.Source)
	}
	out := engine.Execute(compiled, core.ExecuteConfig{})
	if out.Diagnostic != nil || out.Data.Value.Kind != core.KindNull {
		t.Fatalf("outcome = %+v", out)
	}
}

func TestEngineSyntaxError(t *testing.T) {
	engine := newLiveEngine(core.DefaultEngine())
	for _, source := range []string{"while (true", "const x = \"unterminated", "}"} {
		if _, diag := engine.Compile(source); diag == nil || diag.Kind != core.DiagnosticSyntax {
			t.Fatalf("Compile(%q) diagnostic = %+v, want syntax", source, diag)
		}
	}
	if _, diag := engine.CompileModule("((", "mod"); diag == nil || diag.Kind != core.DiagnosticSyntax {
		t.Fatalf("CompileModule diagnostic = %+v", diag)
	}
	if mod, diag := engine.CompileModule("1", "mod"); diag != nil || mod.Name != "mod" {
		t.Fatalf("CompileModule = %+v, %v", mod, diag)
	}
}

func TestNewLiveEngineUnwrapsFallback(t *testing.T) {
	base := core.DefaultEngine()
	nested := newLiveEngine(newLiveEngine(base))
	if _, isLive := nested.fallback.(liveEngine); isLive {
		t.Fatal("fallback is a liveEngine")
	}
	if _, isLive := newLiveEngine(nil).fallback.(liveEngine); isLive {
		t.Fatal("nil fallback resolved to a liveEngine")
	}
	if newLiveEngine(nil).fallback == nil {
		t.Fatal("nil fallback not resolved")
	}
}

func TestInstallEngineRestores(t *testing.T) {
	before := core.DefaultEngine()
	restore := installEngine()
	if _, ok := core.DefaultEngine().(liveEngine); !ok {
		t.Fatal("liveEngine not installed")
	}
	restore()
	if _, ok := core.DefaultEngine().(liveEngine); ok {
		t.Fatal("liveEngine still installed")
	}
	if core.DefaultEngine() != before {
		t.Fatal("previous engine not restored")
	}
}

func TestNewProgramSyntaxErrorThroughEngine(t *testing.T) {
	defer installEngine()()
	_, err := mobile.NewProgram("while (true) __host.post(", inputGlobal)
	var perr *mobile.IsoJSError
	if !errors.As(err, &perr) || perr.Kind != mobile.ErrorSyntax {
		t.Fatalf("err = %v, want a syntax error", err)
	}
}

// captureHandler collects a live run's posts and exit.
type captureHandler struct {
	posts chan string
	exits chan mobile.LiveExit
}

func (c *captureHandler) OnPosts(postsJSON string) { c.posts <- postsJSON }
func (c *captureHandler) OnPostsBytes([]byte)      {}
func (c *captureHandler) OnExit(exit mobile.LiveExit, _ *mobile.IsoJSError) {
	c.exits <- exit
}

func TestEngineThroughLiveRun(t *testing.T) {
	defer installEngine()()
	program, err := mobile.NewProgram(framesScript, inputGlobal)
	if err != nil {
		t.Fatal(err)
	}
	h := &captureHandler{posts: make(chan string, 4), exits: make(chan mobile.LiveExit, 1)}
	run, err := program.StartLive(framesInput(6), h, mobile.LiveOptions{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Deliver(`{"type":"ping"}`); err != nil {
		t.Fatal(err)
	}
	if err := run.Deliver(frameMessage(0.5)); err != nil {
		t.Fatal(err)
	}
	var batch []any
	select {
	case text := <-h.posts:
		if err := json.Unmarshal([]byte(text), &batch); err != nil {
			t.Fatalf("posts %q: %v", text, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no posts")
	}
	if len(batch) != 2 {
		t.Fatalf("batch = %v, want draw and frame", batch)
	}
	checkDraw(t, batch[0], 0.5, 6)
	if batch[1].(map[string]any)["type"] != "frame" {
		t.Fatalf("second post = %v", batch[1])
	}
	run.Stop()
	if exit := <-h.exits; exit != mobile.LiveExitInterrupted {
		t.Fatalf("exit = %v, want interrupted", exit)
	}
}

func TestEchoThroughLiveRun(t *testing.T) {
	defer installEngine()()
	program, err := mobile.NewProgram(echoScript, inputGlobal)
	if err != nil {
		t.Fatal(err)
	}
	h := &captureHandler{posts: make(chan string, 4), exits: make(chan mobile.LiveExit, 1)}
	run, err := program.StartLive("null", h, mobile.LiveOptions{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer run.Stop()
	if err := run.Deliver(`{"i":7}`); err != nil {
		t.Fatal(err)
	}
	select {
	case text := <-h.posts:
		if text != `[{"i":7}]` {
			t.Fatalf("posts = %s", text)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no posts")
	}
}

// ---------- reporting ----------

func TestFormatReport(t *testing.T) {
	times := []time.Duration{3 * time.Millisecond, time.Millisecond, 2 * time.Millisecond}
	got, err := formatReport("x", times)
	if err != nil {
		t.Fatal(err)
	}
	if want := "x: mean 2ms, p50 2ms, p99 3ms, max 3ms (3 runs)"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if times[0] != 3*time.Millisecond {
		t.Fatal("formatReport sorted its input in place")
	}
}

func TestFormatReportPercentiles(t *testing.T) {
	// 1..200 µs, shuffled: p50 is index 100 (101µs), p99 index 198 (199µs).
	times := make([]time.Duration, 200)
	for i := range times {
		times[i] = time.Duration((i*37)%200+1) * time.Microsecond
	}
	got, err := formatReport("w", times)
	if err != nil {
		t.Fatal(err)
	}
	if want := "w: mean 100.5µs, p50 101µs, p99 199µs, max 200µs (200 runs)"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFormatReportSmall(t *testing.T) {
	got, err := formatReport("one", []time.Duration{time.Second})
	if err != nil || got != "one: mean 1s, p50 1s, p99 1s, max 1s (1 runs)" {
		t.Fatalf("got %q, %v", got, err)
	}
	got, err = formatReport("two", []time.Duration{4 * time.Millisecond, 2 * time.Millisecond})
	if err != nil || got != "two: mean 3ms, p50 4ms, p99 4ms, max 4ms (2 runs)" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestFormatReportEmpty(t *testing.T) {
	if _, err := formatReport("none", nil); err == nil {
		t.Fatal("no error for no measurements")
	}
	if err := report(io.Discard, "none", nil); err == nil {
		t.Fatal("report: no error for no measurements")
	}
}

func TestReportWritesLine(t *testing.T) {
	var out bytes.Buffer
	if err := report(&out, "r", []time.Duration{time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "r: mean 1ms, p50 1ms, p99 1ms, max 1ms (1 runs)\n" {
		t.Fatalf("got %q", out.String())
	}
}

// ---------- process metrics ----------

func TestParseProcStatCPUSeconds(t *testing.T) {
	// Fields after the command name: state ppid pgrp session tty tpgid flags minflt cminflt
	// majflt cmajflt utime stime ...
	stat := "1234 (my (odd) cmd) S 1 2 3 4 5 6 7 8 9 10 250 75 0 0 20 0"
	got, ok := parseProcStatCPUSeconds(stat)
	if !ok || math.Abs(got-3.25) > 1e-12 {
		t.Fatalf("got %v, %v, want 3.25", got, ok)
	}
	if got, ok := parseProcStatCPUSeconds("1 (x) S 1 2 3 4 5 6 7 8 9 10 abc 50"); !ok || got != 0.5 {
		t.Fatalf("unparsable utime: got %v, %v", got, ok)
	}
	for _, bad := range []string{"", "no parenthesis 1 2 3", "1 (x) S 1 2 3", "1 (x) S 1 2 3 4 5 6 7 8 9 10 11"} {
		if _, ok := parseProcStatCPUSeconds(bad); ok {
			t.Fatalf("parsed %q", bad)
		}
	}
}

func TestParsePSCpuTime(t *testing.T) {
	tests := map[string]float64{
		"   0:00.05\n": 0.05,
		"00:01.25":     1.25,
		"1:02:03.50":   3723.5,
		"3.5":          3.5,
		"":             0,
		"  \n":         0,
		"abc":          0,
		"x:10.00":      10,
	}
	for in, want := range tests {
		if got := parsePSCpuTime(in); math.Abs(got-want) > 1e-9 {
			t.Errorf("parsePSCpuTime(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestParsePSRSSKB(t *testing.T) {
	tests := map[string]uint64{" 12345\n": 12345, "0": 0, "": 0, "-5": 0, "12k": 0}
	for in, want := range tests {
		if got := parsePSRSSKB(in); got != want {
			t.Errorf("parsePSRSSKB(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestOSMetricsUsesProc(t *testing.T) {
	m := osMetrics{
		readFile: func(path string) ([]byte, error) {
			if path != procStatPath {
				t.Fatalf("read %s", path)
			}
			return []byte("1 (x) S 1 2 3 4 5 6 7 8 9 10 100 100 0"), nil
		},
		ps: func(string) (string, error) { t.Fatal("ps called"); return "", nil },
	}
	if got := m.CPUSeconds(); got != 2 {
		t.Fatalf("CPUSeconds = %v, want 2", got)
	}
}

func TestOSMetricsFallsBackToPS(t *testing.T) {
	var fields []string
	ps := func(field string) (string, error) {
		fields = append(fields, field)
		switch field {
		case "cputime=":
			return "01:30.00\n", nil
		case "rss=":
			return " 2048\n", nil
		}
		return "", errors.New("unknown field")
	}
	missing := osMetrics{readFile: func(string) ([]byte, error) { return nil, errors.New("no /proc") }, ps: ps}
	if got := missing.CPUSeconds(); got != 90 {
		t.Fatalf("CPUSeconds = %v, want 90", got)
	}
	malformed := osMetrics{readFile: func(string) ([]byte, error) { return []byte("garbage"), nil }, ps: ps}
	if got := malformed.CPUSeconds(); got != 90 {
		t.Fatalf("malformed CPUSeconds = %v, want 90", got)
	}
	if got := missing.RSSKB(); got != 2048 {
		t.Fatalf("RSSKB = %v, want 2048", got)
	}
	if strings.Join(fields, ",") != "cputime=,cputime=,rss=" {
		t.Fatalf("ps fields = %v", fields)
	}
}

func TestOSMetricsPSFailure(t *testing.T) {
	m := osMetrics{
		readFile: func(string) ([]byte, error) { return nil, errors.New("no /proc") },
		ps:       func(string) (string, error) { return "", errors.New("no ps") },
	}
	if m.CPUSeconds() != 0 || m.RSSKB() != 0 {
		t.Fatal("failed samples aren't 0")
	}
}

func TestOSMetricsReal(t *testing.T) {
	m := newOSMetrics()
	// Burn a little CPU so the sample is meaningful.
	x := 0.0
	for i := 0; i < 1_000_000; i++ {
		x += math.Sqrt(float64(i))
	}
	_ = x
	if cpu := m.CPUSeconds(); cpu < 0 || math.IsNaN(cpu) {
		t.Fatalf("CPUSeconds = %v", cpu)
	}
	if _, err := psField("rss="); err == nil {
		if rss := m.RSSKB(); rss == 0 {
			t.Fatal("RSSKB = 0 with ps available")
		}
	}
}

// ---------- benchmark ----------

func TestFrameMessage(t *testing.T) {
	var msg struct {
		Type  string `json:"type"`
		Frame map[string]any
	}
	text := frameMessage(1.0 / 60)
	if err := json.Unmarshal([]byte(text), &msg); err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	want := map[string]any{
		"id": "c", "t": 1.0 / 60, "dt": 0.0167, "width": 360.0, "height": 160.0, "scale": 3.0,
		"pointer": nil, "dark": true,
	}
	if msg.Type != "frame" || fmt.Sprint(msg.Frame) != fmt.Sprint(want) {
		t.Fatalf("frame = %v", msg.Frame)
	}
	if !strings.Contains(frameMessage(0), `"t":0,`) {
		t.Fatalf("t=0 frame = %s", frameMessage(0))
	}
	if framesInput(48) != `{"dots":48}` {
		t.Fatalf("input = %s", framesInput(48))
	}
}

func TestWaitPost(t *testing.T) {
	posts := make(chan time.Time, 1)
	now := time.Now()
	posts <- now
	if got, err := waitPost(posts, time.Second); err != nil || !got.Equal(now) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := waitPost(posts, 5*time.Millisecond); err == nil || !strings.Contains(err.Error(), "no post within") {
		t.Fatalf("err = %v, want a timeout", err)
	}
}

func TestSaturatingSub(t *testing.T) {
	if saturatingSub(10, 3) != 7 || saturatingSub(3, 10) != 0 || saturatingSub(5, 5) != 0 {
		t.Fatal("saturatingSub wrong")
	}
}

var reportLines = []*regexp.Regexp{
	regexp.MustCompile(`^wake to post \(deliver -> receive -> post -> on_posts\): mean \S+, p50 \S+, p99 \S+, max \S+ \(20 runs\)$`),
	regexp.MustCompile(`^60 fps frame \(deliver -> 50 commands posted\): mean \S+, p50 \S+, p99 \S+, max \S+ \(12 runs\)$`),
	regexp.MustCompile(`^60 fps: \d+\.\d% of one core over \d+\.\d s, \d+\.\d\d ms CPU per frame \(whole process: this loop and the run\)$`),
	regexp.MustCompile(`^paused: \d+ ms of CPU over \d+ s$`),
	regexp.MustCompile(`^idle live run: \d+ KB resident each \(4 runs waiting in receive\)$`),
}

func TestRunEndToEnd(t *testing.T) {
	var out, errOut syncBuffer
	metrics := &fakeMetrics{cpu: []float64{1, 1.012, 1.012, 1.032}, rss: []uint64{1000, 1400}}
	before := core.DefaultEngine()
	if err := run(fastConfig(&out, &errOut, metrics)); err != nil {
		t.Fatalf("run: %v (stderr %q)", err, errOut.String())
	}
	if core.DefaultEngine() != before {
		t.Fatal("run left its engine installed")
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != len(reportLines) {
		t.Fatalf("output:\n%s", out.String())
	}
	for i, re := range reportLines {
		if !re.MatchString(lines[i]) {
			t.Fatalf("line %d = %q, want %v", i, lines[i], re)
		}
	}
	if !strings.HasSuffix(lines[2], ", 1.00 ms CPU per frame (whole process: this loop and the run)") {
		t.Fatalf("cpu line = %q", lines[2])
	}
	if lines[3] != "paused: 20 ms of CPU over 0 s" {
		t.Fatalf("paused line = %q", lines[3])
	}
	if lines[4] != "idle live run: 100 KB resident each (4 runs waiting in receive)" {
		t.Fatalf("idle line = %q", lines[4])
	}
	if errOut.String() != "" {
		t.Fatalf("stderr = %q", errOut.String())
	}
}

func TestRunSaturatingRSS(t *testing.T) {
	var out, errOut syncBuffer
	metrics := &fakeMetrics{cpu: []float64{0}, rss: []uint64{5000, 1000}}
	if err := run(fastConfig(&out, &errOut, metrics)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "idle live run: 0 KB resident each (4 runs waiting in receive)\n") {
		t.Fatalf("output:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "60 fps: 0.0% of one core") {
		t.Fatalf("output:\n%s", out.String())
	}
}

func TestRunWithOSMetrics(t *testing.T) {
	var out, errOut syncBuffer
	if err := run(fastConfig(&out, &errOut, newOSMetrics())); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out.String(), "\n"); n != len(reportLines) {
		t.Fatalf("output:\n%s", out.String())
	}
}

func TestRunInvalidConfig(t *testing.T) {
	metrics := &fakeMetrics{cpu: []float64{0}, rss: []uint64{0}}
	mutations := map[string]func(*config){
		"wake iterations": func(c *config) { c.WakeIterations = 0 },
		"frame count":     func(c *config) { c.FrameCount = -1 },
		"frame rate":      func(c *config) { c.FrameRateHz = 0 },
		"nan frame rate":  func(c *config) { c.FrameRateHz = math.NaN() },
		"frame dots":      func(c *config) { c.FrameDots = -1 },
		"idle runs":       func(c *config) { c.IdleRuns = 0 },
		"receive timeout": func(c *config) { c.ReceiveTimeout = 0 },
		"out":             func(c *config) { c.Out = nil },
		"metrics":         func(c *config) { c.Metrics = nil },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			cfg := fastConfig(io.Discard, io.Discard, metrics)
			mutate(&cfg)
			if err := run(cfg); err == nil {
				t.Fatal("no error")
			}
		})
	}
}

func TestRunSyntaxErrors(t *testing.T) {
	metrics := &fakeMetrics{cpu: []float64{0}, rss: []uint64{0}}
	cfg := fastConfig(io.Discard, io.Discard, metrics)
	cfg.EchoSource = "while (true) __host.post("
	err := run(cfg)
	var perr *mobile.IsoJSError
	if !errors.As(err, &perr) || perr.Kind != mobile.ErrorSyntax || !strings.HasPrefix(err.Error(), "wake to post: ") {
		t.Fatalf("err = %v, want a wake-to-post syntax error", err)
	}

	cfg = fastConfig(io.Discard, io.Discard, metrics)
	cfg.FramesSource = "while (true) {"
	err = run(cfg)
	if !errors.As(err, &perr) || perr.Kind != mobile.ErrorSyntax || !strings.HasPrefix(err.Error(), "60 fps: ") {
		t.Fatalf("err = %v, want a 60 fps syntax error", err)
	}
}

func TestRunTimeoutWhenNothingPosts(t *testing.T) {
	// The frames program can't run the wake phase (its input is null), so no post arrives.
	var out, errOut syncBuffer
	cfg := fastConfig(&out, &errOut, &fakeMetrics{cpu: []float64{0}, rss: []uint64{0}})
	cfg.EchoSource = framesScript
	cfg.ReceiveTimeout = 50 * time.Millisecond
	err := run(cfg)
	if err == nil || !strings.HasPrefix(err.Error(), "wake to post: ") {
		t.Fatalf("err = %v, want a wake-to-post failure", err)
	}
	if out.String() != "" {
		t.Fatalf("reported %q", out.String())
	}
}

func TestRunFrameTimeout(t *testing.T) {
	// A program that completes at once never posts a frame: the phase fails on delivery or
	// on the wait, and the handler reports the completed exit.
	var out, errOut syncBuffer
	cfg := fastConfig(&out, &errOut, &fakeMetrics{cpu: []float64{0}, rss: []uint64{0}})
	cfg.FramesSource = "null"
	cfg.ReceiveTimeout = 50 * time.Millisecond
	err := run(cfg)
	if err == nil || !strings.HasPrefix(err.Error(), "60 fps: ") {
		t.Fatalf("err = %v, want a 60 fps failure", err)
	}
	if !strings.Contains(errOut.String(), "exit: completed") {
		t.Fatalf("stderr = %q, want the completed exit", errOut.String())
	}
}

// ---------- command line ----------

func TestRunMainSuccess(t *testing.T) {
	var out, errOut syncBuffer
	code := runMain([]string{"-wake", "5", "-frames", "3", "-dots", "8", "-idle", "2", "-pause", "1ms"}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("code = %d, stderr %q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "(5 runs)") || !strings.Contains(out.String(), "(3 runs)") ||
		!strings.Contains(out.String(), "(2 runs waiting in receive)") {
		t.Fatalf("output:\n%s", out.String())
	}
}

func TestRunMainExitCodes(t *testing.T) {
	tests := []struct {
		name string
		args []string
		code int
		err  string
	}{
		{"help", []string{"-h"}, exitOK, "Usage"},
		{"unknown flag", []string{"-nope"}, exitUsage, "flag provided but not defined"},
		{"bad value", []string{"-wake", "many"}, exitUsage, "invalid value"},
		{"extra arguments", []string{"extra"}, exitUsage, "unexpected arguments: extra"},
		{"invalid config", []string{"-wake", "0"}, exitError, "live: wake iterations must be positive"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if code := runMain(tt.args, &out, &errOut); code != tt.code {
				t.Fatalf("code = %d, want %d (stderr %q)", code, tt.code, errOut.String())
			}
			if !strings.Contains(errOut.String(), tt.err) {
				t.Fatalf("stderr = %q, want %q", errOut.String(), tt.err)
			}
		})
	}
}

func TestDefaultConfig(t *testing.T) {
	cfg := defaultConfig()
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	if cfg.WakeIterations != 2000 || cfg.FrameCount != 600 || cfg.FrameRateHz != 60 || cfg.FrameDots != 48 ||
		cfg.IdleRuns != 100 || cfg.PauseDuration != 2*time.Second || cfg.ReceiveTimeout != time.Second ||
		cfg.WakeInterval != 500*time.Microsecond || cfg.IdleBeforeDelay != 100*time.Millisecond ||
		cfg.IdleAfterDelay != 200*time.Millisecond || cfg.EchoSource != echoScript || cfg.FramesSource != framesScript {
		t.Fatalf("defaults = %+v", cfg)
	}
}
