// Command live drives a live loop through the mobile bindings and reports its costs:
//
//   - wake-to-post latency: Deliver a message to a program waiting in __host.receive() until
//     its __host.post reaches the handler;
//   - a 60 fps loop driven by delivered frame messages, the program drawing a background and
//     a ring of dots each frame: time per frame and process CPU, then CPU while paused;
//   - the memory of an idle live run (waiting in receive).
//
// Usage:
//
//	go run ./mobile/examples/live
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aperturerobotics/isojs/core"
	"github.com/aperturerobotics/isojs/mobile"
)

// echoScript posts back every message it receives.
const echoScript = "while (true) __host.post(await __host.receive())"

// framesScript draws a background and a ring of orbiting dots for every frame message.
const framesScript = `
const { dots } = __input()
while (true) {
  const m = await __host.receive()
  if (m.type !== "frame") continue
  const t = m.frame.t, commands = [["rect", 0, 0, m.frame.width, m.frame.height, { fill: "bg" }]]
  for (let i = 0; i < dots; i++) {
    const a = t * 2 + (i * Math.PI * 2) / dots
    commands.push(["circle", 180 + Math.cos(a) * 60, 80 + Math.sin(a) * 40, 4 + (i % 3), { fill: i % 2 ? "accent" : "#ff8800" }])
  }
  __host.post({ type: "draw", id: "c", commands })
  __host.post({ type: "frame" })
}
`

// inputGlobal is the name of the input function the programs read their input through.
const inputGlobal = "__input"

// Benchmark defaults.
const (
	defaultWakeIterations  = 2000
	defaultWakeInterval    = 500 * time.Microsecond
	defaultReceiveTimeout  = time.Second
	defaultFrameCount      = 600
	defaultFrameRateHz     = 60.0
	defaultFrameDots       = 48
	defaultPauseDuration   = 2 * time.Second
	defaultIdleBeforeDelay = 100 * time.Millisecond
	defaultIdleAfterDelay  = 200 * time.Millisecond
	defaultIdleRuns        = 100
)

// Frame message fields delivered to the frames program.
const (
	frameDt     = 0.0167
	frameWidth  = 360
	frameHeight = 160
	frameScale  = 3
	frameID     = "c"
)

// Drawing parameters of the frames program.
const (
	orbitSpeed   = 2.0
	orbitCenterX = 180.0
	orbitCenterY = 80.0
	orbitRadiusX = 60.0
	orbitRadiusY = 40.0
	dotBaseSize  = 4
	dotSizeSteps = 3
	fillBackdrop = "bg"
	fillAccent   = "accent"
	fillOrange   = "#ff8800"
)

// postsBuffer is how many post timestamps a handler holds before it drops new ones.
const postsBuffer = 64

// Process metric constants.
const (
	// procStatPath is the Linux per-process status file.
	procStatPath = "/proc/self/stat"
	// procStatUtimeField is the index of utime among the fields after the command name;
	// stime follows it.
	procStatUtimeField = 11
	// clockTicksPerSecond is the USER_HZ the kernel reports CPU times in.
	clockTicksPerSecond = 100.0
	// secondsPerMinute converts the minutes and hours of ps cputime.
	secondsPerMinute = 60.0
	// percentileP99 is the p99 percentile, as a whole percent.
	percentileP99 = 99
	// percent converts a fraction to a percentage.
	percent = 100.0
	// msPerSecond converts seconds to milliseconds.
	msPerSecond = 1000.0
)

// Exit codes of runMain.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

// config controls the benchmark: how many iterations each phase runs, its pacing, and where
// results and process metrics go.
type config struct {
	// WakeIterations is how many messages the wake-to-post phase delivers.
	WakeIterations int
	// WakeInterval is the pause before each wake-to-post delivery.
	WakeInterval time.Duration
	// ReceiveTimeout bounds every wait for a post.
	ReceiveTimeout time.Duration
	// FrameCount is how many frames the frame phase delivers.
	FrameCount int
	// FrameRateHz paces the frame phase.
	FrameRateHz float64
	// FrameDots is the number of dots the frames program draws.
	FrameDots int
	// PauseDuration is how long CPU is measured while the frames run is paused.
	PauseDuration time.Duration
	// IdleBeforeDelay is the settling time before the idle phase's first RSS sample.
	IdleBeforeDelay time.Duration
	// IdleAfterDelay is the settling time after the idle runs start.
	IdleAfterDelay time.Duration
	// IdleRuns is how many idle live runs the idle phase starts.
	IdleRuns int
	// EchoSource is the program of the wake-to-post phase.
	EchoSource string
	// FramesSource is the program of the frame and idle phases.
	FramesSource string
	// Out receives the report.
	Out io.Writer
	// ErrOut receives warnings and unexpected exits.
	ErrOut io.Writer
	// Metrics samples the process's CPU and memory.
	Metrics processMetrics
}

// defaultConfig returns the full benchmark writing to stdout and stderr.
func defaultConfig() config {
	return config{
		WakeIterations:  defaultWakeIterations,
		WakeInterval:    defaultWakeInterval,
		ReceiveTimeout:  defaultReceiveTimeout,
		FrameCount:      defaultFrameCount,
		FrameRateHz:     defaultFrameRateHz,
		FrameDots:       defaultFrameDots,
		PauseDuration:   defaultPauseDuration,
		IdleBeforeDelay: defaultIdleBeforeDelay,
		IdleAfterDelay:  defaultIdleAfterDelay,
		IdleRuns:        defaultIdleRuns,
		EchoSource:      echoScript,
		FramesSource:    framesScript,
		Out:             os.Stdout,
		ErrOut:          os.Stderr,
		Metrics:         newOSMetrics(),
	}
}

// validate rejects configurations the phases can't run.
func (c config) validate() error {
	switch {
	case c.WakeIterations <= 0:
		return errors.New("wake iterations must be positive")
	case c.FrameCount <= 0:
		return errors.New("frame count must be positive")
	case c.FrameRateHz <= 0 || math.IsNaN(c.FrameRateHz) || math.IsInf(c.FrameRateHz, 0):
		return errors.New("frame rate must be positive and finite")
	case c.FrameDots < 0:
		return errors.New("frame dots must not be negative")
	case c.IdleRuns <= 0:
		return errors.New("idle runs must be positive")
	case c.ReceiveTimeout <= 0:
		return errors.New("receive timeout must be positive")
	case c.Out == nil || c.ErrOut == nil:
		return errors.New("output writers must be set")
	case c.Metrics == nil:
		return errors.New("process metrics must be set")
	}
	return nil
}

// ---------- handler ----------

// timingHandler records when each batch of posts arrives, and reports warnings and
// unexpected exits.
type timingHandler struct {
	posts  chan<- time.Time
	errOut io.Writer
	now    func() time.Time
}

// newTimingHandler returns a handler sending arrival times to posts and reports to errOut.
func newTimingHandler(posts chan<- time.Time, errOut io.Writer) *timingHandler {
	return &timingHandler{posts: posts, errOut: errOut, now: time.Now}
}

// OnPosts sends the arrival time of a batch of posts; a full channel drops it, so the run
// never blocks on its handler.
func (h *timingHandler) OnPosts(string) {
	select {
	case h.posts <- h.now():
	default:
	}
}

// OnPostsBytes ignores encoded posts: the benchmark runs without an encoder.
func (h *timingHandler) OnPostsBytes([]byte) {}

// OnWarning reports a warning of the run.
func (h *timingHandler) OnWarning(message string) {
	fmt.Fprintf(h.errOut, "warning: %s\n", message)
}

// OnGpuCanvas ignores GPU canvases: the benchmark draws none.
func (h *timingHandler) OnGpuCanvas(*string, mobile.GpuCanvasState) {}

// OnExit reports any exit other than the benchmark stopping the run.
func (h *timingHandler) OnExit(exit mobile.LiveExit, err *mobile.IsoJSError) {
	if exit == mobile.LiveExitInterrupted {
		return
	}
	if err != nil {
		fmt.Fprintf(h.errOut, "exit: %s: %v\n", liveExitName(exit), err)
		return
	}
	fmt.Fprintf(h.errOut, "exit: %s\n", liveExitName(exit))
}

// liveExitName names a live run's exit.
func liveExitName(exit mobile.LiveExit) string {
	switch exit {
	case mobile.LiveExitCompleted:
		return "completed"
	case mobile.LiveExitInterrupted:
		return "interrupted"
	case mobile.LiveExitFailed:
		return "failed"
	default:
		return fmt.Sprintf("unknown(%d)", uint8(exit))
	}
}

// lockedWriter serializes writes from the benchmark and its runs' goroutines.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

// Write writes p under the lock.
func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// ---------- engine ----------

// liveEngine executes the benchmark's two programs natively against the host functions a
// live run provides (__input, __host.receive and __host.post); any other source goes to the
// fallback engine, which also checks every source's syntax.
type liveEngine struct {
	fallback core.Engine
}

// newLiveEngine returns an engine falling back to fallback (unwrapping another liveEngine
// so the fallback never recurses).
func newLiveEngine(fallback core.Engine) liveEngine {
	for {
		inner, ok := fallback.(liveEngine)
		if !ok {
			break
		}
		fallback = inner.fallback
	}
	if fallback == nil {
		// Without a fallback, use the registered default, or the one it wraps.
		fallback = core.DefaultEngine()
		if inner, ok := fallback.(liveEngine); ok {
			fallback = inner.fallback
		}
	}
	return liveEngine{fallback: fallback}
}

// installEngine registers a liveEngine as the default engine and returns a function that
// restores the previous one.
func installEngine() func() {
	prev := core.DefaultEngine()
	core.SetDefaultEngine(newLiveEngine(prev))
	return func() { core.SetDefaultEngine(prev) }
}

// Compile checks source with the fallback engine, so invalid syntax is a DiagnosticSyntax.
func (e liveEngine) Compile(source string) (core.Compiled, *core.Diagnostic) {
	compiled, diag := e.fallback.Compile(source)
	if diag != nil {
		return core.Compiled{}, diag
	}
	compiled.Source = source
	return compiled, nil
}

// CompileModule compiles modules with the fallback engine.
func (e liveEngine) CompileModule(source string, name string) (core.CompiledModule, *core.Diagnostic) {
	return e.fallback.CompileModule(source, name)
}

// Execute runs the echo and frames programs natively, and anything else on the fallback.
func (e liveEngine) Execute(compiled core.Compiled, cfg core.ExecuteConfig) core.Outcome {
	switch compiled.Source {
	case echoScript:
		return outcome(runEcho(newHost(cfg.Globals)))
	case framesScript:
		return outcome(runFrames(newHost(cfg.Globals)))
	default:
		compiled.Engine = e.fallback
		return e.fallback.Execute(compiled, cfg)
	}
}

// outcome turns a program's error into its failed outcome.
func outcome(err error) core.Outcome {
	if err == nil {
		return core.Outcome{Data: core.Data{Value: core.Undefined()}}
	}
	return core.Outcome{Diagnostic: toDiagnostic(err)}
}

// toDiagnostic describes a program's error as a runtime diagnostic.
func toDiagnostic(err error) *core.Diagnostic {
	// Return a diagnostic the error already is, or one made from a core failure,
	// or a generic runtime error.
	var diag *core.Diagnostic
	if errors.As(err, &diag) {
		return diag
	}
	var failure core.Failure
	if errors.As(err, &failure) && failure.Kind != "" {
		return &core.Diagnostic{Kind: core.DiagnosticRuntime, RuntimeKind: failure.Kind, Message: failure.Message}
	}
	return &core.Diagnostic{Kind: core.DiagnosticRuntime, RuntimeKind: "Error", Message: err.Error()}
}

// typeError is the TypeError a program throws on a property read of null or undefined.
func typeError(message string) error {
	return &core.Diagnostic{Kind: core.DiagnosticRuntime, RuntimeKind: "TypeError", Message: message}
}

// host is the program's view of its globals.
type host struct {
	globals map[string]core.HostValue
}

// newHost indexes the run's globals by name.
func newHost(globals []core.NamedGlobal) host {
	h := host{globals: make(map[string]core.HostValue, len(globals))}
	for _, g := range globals {
		h.globals[g.Name] = g.Value
	}
	return h
}

// call calls the global function name, or the method of a global object when method is set.
func (h host) call(name, method string, args ...core.HostValue) (core.HostValue, error) {
	// Name the callee for the error message, then look up the function.
	label := name
	if method != "" {
		label = name + "." + method
	}
	fn, ok := h.globals[name]
	if ok && method != "" {
		fn, ok = fn.Field(method)
	}
	if !ok || fn.Kind != core.KindFunction {
		return core.Undefined(), &core.Diagnostic{
			Kind:        core.DiagnosticRuntime,
			RuntimeKind: "TypeError",
			Message:     label + " is not a function",
		}
	}
	return fn.Call(args, &core.CallContext{})
}

// receive awaits the next delivered message.
func (h host) receive() (core.HostValue, error) { return h.call("__host", "receive") }

// post posts message to the app.
func (h host) post(message core.HostValue) error {
	_, err := h.call("__host", "post", message)
	return err
}

// runEcho posts back every received message until receive fails (the run is stopping).
func runEcho(h host) error {
	for {
		message, err := h.receive()
		if err != nil {
			return err
		}
		if err := h.post(message); err != nil {
			return err
		}
	}
}

// runFrames reads the dot count, then draws every frame message it receives until receive
// fails (the run is stopping).
func runFrames(h host) error {
	// Read the dot count from the input, failing as the program would for a null
	// input.
	input, err := h.call(inputGlobal, "")
	if err != nil {
		return err
	}
	if input.Kind == core.KindUndefined || input.Kind == core.KindNull {
		return typeError("cannot destructure 'dots' of the input")
	}
	dots := 0.0
	if d, ok := input.Field("dots"); ok && d.Kind == core.KindNumber {
		dots = d.Number
	}
	for {
		m, err := h.receive()
		if err != nil {
			return err
		}
		if m.Kind == core.KindUndefined || m.Kind == core.KindNull {
			return typeError("cannot read property 'type' of the message")
		}
		if kind, _ := m.Field("type"); kind.Kind != core.KindString || kind.Str != "frame" {
			continue
		}
		frame, _ := m.Field("frame")
		if frame.Kind == core.KindUndefined || frame.Kind == core.KindNull {
			return typeError("cannot read property 't' of the frame")
		}
		if err := h.post(drawMessage(frame, dots)); err != nil {
			return err
		}
		if err := h.post(core.ObjectValue(core.HostField{Key: "type", Value: core.StringValue("frame")})); err != nil {
			return err
		}
	}
}

// drawMessage builds the draw post of one frame: the background, then dots orbiting.
func drawMessage(frame core.HostValue, dots float64) core.HostValue {
	// Read the frame's time and size, then make the background rectangle command.
	t := math.NaN()
	if v, _ := frame.Field("t"); v.Kind == core.KindNumber {
		t = v.Number
	}
	width, _ := frame.Field("width")
	height, _ := frame.Field("height")
	commands := []core.HostValue{core.ArrayValue([]core.HostValue{
		core.StringValue("rect"), core.NumberValue(0), core.NumberValue(0), width, height,
		fill(fillBackdrop),
	})}
	for i := 0; float64(i) < dots; i++ {
		a := t*orbitSpeed + (float64(i)*math.Pi*2)/dots
		color := fillOrange
		if i%2 != 0 {
			color = fillAccent
		}
		commands = append(commands, core.ArrayValue([]core.HostValue{
			core.StringValue("circle"),
			core.NumberValue(orbitCenterX + math.Cos(a)*orbitRadiusX),
			core.NumberValue(orbitCenterY + math.Sin(a)*orbitRadiusY),
			core.NumberValue(float64(dotBaseSize + i%dotSizeSteps)),
			fill(color),
		}))
	}
	return core.ObjectValue(
		core.HostField{Key: "type", Value: core.StringValue("draw")},
		core.HostField{Key: "id", Value: core.StringValue(frameID)},
		core.HostField{Key: "commands", Value: core.ArrayValue(commands)},
	)
}

// fill is a command's style object.
func fill(color string) core.HostValue {
	return core.ObjectValue(core.HostField{Key: "fill", Value: core.StringValue(color)})
}

// ---------- benchmark ----------

// run registers the engine and runs the three phases, printing their reports to cfg.Out.
func run(cfg config) error {
	// Check the configuration and install the engine.
	if err := cfg.validate(); err != nil {
		return err
	}
	restore := installEngine()
	defer restore()
	errOut := &lockedWriter{w: cfg.ErrOut}

	// Run the three phases in order.
	if err := wakePhase(cfg, errOut); err != nil {
		return fmt.Errorf("wake to post: %w", err)
	}
	if err := framePhase(cfg, errOut); err != nil {
		return fmt.Errorf("60 fps: %w", err)
	}
	if err := idlePhase(cfg, errOut); err != nil {
		return fmt.Errorf("idle live runs: %w", err)
	}
	return nil
}

// framesInput is the frames program's input.
func framesInput(dots int) string { return fmt.Sprintf(`{"dots":%d}`, dots) }

// frameMessage is the frame message delivered at time t.
func frameMessage(t float64) string {
	return fmt.Sprintf(
		`{"type":"frame","frame":{"id":%q,"t":%s,"dt":%s,"width":%d,"height":%d,"scale":%d,"pointer":null,"dark":true}}`,
		frameID, strconv.FormatFloat(t, 'f', -1, 64), strconv.FormatFloat(frameDt, 'f', -1, 64),
		frameWidth, frameHeight, frameScale,
	)
}

// startTimed starts program with input, its posts' arrival times going to the returned channel.
func startTimed(program *mobile.Program, input string, errOut io.Writer) (*mobile.LiveRun, <-chan time.Time, error) {
	posts := make(chan time.Time, postsBuffer)
	live, err := program.StartLive(input, newTimingHandler(posts, errOut), mobile.LiveOptions{}, nil, nil)
	if err != nil {
		return nil, nil, err
	}
	return live, posts, nil
}

// waitPost waits up to timeout for the next batch of posts.
func waitPost(posts <-chan time.Time, timeout time.Duration) (time.Time, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case at := <-posts:
		return at, nil
	case <-timer.C:
		return time.Time{}, fmt.Errorf("no post within %v", timeout)
	}
}

// wakePhase measures delivering a message to a waiting program until its post arrives.
func wakePhase(cfg config, errOut io.Writer) error {
	// Compile the echo program and start it as a live run.
	program, err := mobile.NewProgram(cfg.EchoSource, inputGlobal)
	if err != nil {
		return err
	}
	echo, posts, err := startTimed(program, "null", errOut)
	if err != nil {
		return err
	}
	defer echo.Stop()

	// Deliver one message at a time, each after a short pause, and time its echo.
	latencies := make([]time.Duration, 0, cfg.WakeIterations)
	for i := 0; i < cfg.WakeIterations; i++ {
		time.Sleep(cfg.WakeInterval) //gostyle:timer deadline
		sent := time.Now()
		if err := echo.Deliver(fmt.Sprintf(`{"i":%d}`, i)); err != nil {
			return err
		}
		at, err := waitPost(posts, cfg.ReceiveTimeout)
		if err != nil {
			return err
		}
		latencies = append(latencies, at.Sub(sent))
	}
	echo.Stop()
	return report(cfg.Out, "wake to post (deliver -> receive -> post -> on_posts)", latencies)
}

// framePhase drives the frames program at the frame rate, then measures it paused.
func framePhase(cfg config, errOut io.Writer) error {
	// Compile the frames program and start it as a live run.
	program, err := mobile.NewProgram(cfg.FramesSource, inputGlobal)
	if err != nil {
		return err
	}
	frames, posts, err := startTimed(program, framesInput(cfg.FrameDots), errOut)
	if err != nil {
		return err
	}
	defer frames.Stop()

	// Deliver each frame at its due time and time its posts.
	cpu0 := cfg.Metrics.CPUSeconds()
	start := time.Now()
	perFrame := make([]time.Duration, 0, cfg.FrameCount)
	for i := 0; i < cfg.FrameCount; i++ {
		t := float64(i) / cfg.FrameRateHz
		due := start.Add(time.Duration(t * float64(time.Second)))
		if wait := time.Until(due); wait > 0 {
			time.Sleep(wait) //gostyle:timer deadline
		}
		sent := time.Now()
		if err := frames.Deliver(frameMessage(t)); err != nil {
			return err
		}
		at, err := waitPost(posts, cfg.ReceiveTimeout)
		if err != nil {
			return err
		}
		perFrame = append(perFrame, at.Sub(sent))
	}
	wall := time.Since(start).Seconds()
	cpu := cfg.Metrics.CPUSeconds() - cpu0

	// Paused: nothing should run.
	frames.Pause()
	pausedCPU0 := cfg.Metrics.CPUSeconds()
	time.Sleep(cfg.PauseDuration) //gostyle:timer deadline
	pausedCPU := cfg.Metrics.CPUSeconds() - pausedCPU0
	frames.Stop()

	// Print the frame times, then the CPU share and the paused CPU.
	if err := report(cfg.Out, "60 fps frame (deliver -> 50 commands posted)", perFrame); err != nil {
		return err
	}
	share := 0.0
	if wall > 0 {
		share = cpu / wall * percent
	}
	fmt.Fprintf(cfg.Out,
		"60 fps: %.1f%% of one core over %.1f s, %.2f ms CPU per frame (whole process: this loop and the run)\n",
		share, wall, cpu*msPerSecond/float64(cfg.FrameCount))
	fmt.Fprintf(cfg.Out, "paused: %.0f ms of CPU over %.0f s\n", pausedCPU*msPerSecond, cfg.PauseDuration.Seconds())
	return nil
}

// idlePhase measures the resident memory of live runs waiting in receive.
func idlePhase(cfg config, errOut io.Writer) error {
	// Compile the frames program, wait, and take the baseline memory.
	program, err := mobile.NewProgram(cfg.FramesSource, inputGlobal)
	if err != nil {
		return err
	}
	time.Sleep(cfg.IdleBeforeDelay) //gostyle:timer deadline
	before := cfg.Metrics.RSSKB()

	// Start the runs, keeping each (and its posts) alive until the measurement is taken.
	runs := make([]*mobile.LiveRun, 0, cfg.IdleRuns)
	defer func() {
		for _, r := range runs {
			r.Stop()
		}
	}()
	held := make([]<-chan time.Time, 0, cfg.IdleRuns)
	for i := 0; i < cfg.IdleRuns; i++ {
		r, posts, err := startTimed(program, framesInput(cfg.FrameDots), errOut)
		if err != nil {
			return err
		}
		runs = append(runs, r)
		held = append(held, posts)
	}
	time.Sleep(cfg.IdleAfterDelay) //gostyle:timer deadline
	after := cfg.Metrics.RSSKB()

	// Print the memory used by each run.
	fmt.Fprintf(cfg.Out, "idle live run: %d KB resident each (%d runs waiting in receive)\n",
		saturatingSub(after, before)/uint64(cfg.IdleRuns), len(held))
	return nil
}

// saturatingSub returns a - b, or 0 when b is larger.
func saturatingSub(a, b uint64) uint64 {
	if b > a {
		return 0
	}
	return a - b
}

// ---------- reporting ----------

// formatReport summarizes times: mean, p50, p99 and max.
func formatReport(what string, times []time.Duration) (string, error) {
	// Fail when there are no measurements, then sort a copy and sum it.
	n := len(times)
	if n == 0 {
		return "", fmt.Errorf("%s: no measurements", what)
	}
	sorted := slices.Clone(times)
	slices.Sort(sorted)
	var sum time.Duration
	for _, t := range sorted {
		sum += t
	}
	mean := sum / time.Duration(n)
	return fmt.Sprintf("%s: mean %v, p50 %v, p99 %v, max %v (%d runs)",
		what, mean, sorted[n/2], sorted[n*percentileP99/100], sorted[n-1], n), nil
}

// report prints the summary of times to out.
func report(out io.Writer, what string, times []time.Duration) error {
	line, err := formatReport(what, times)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, line)
	return err
}

// ---------- process metrics ----------

// processMetrics samples the process's CPU time and resident memory.
type processMetrics interface {
	// CPUSeconds is the process's CPU time so far, user and system.
	CPUSeconds() float64
	// RSSKB is the process's resident memory in KB.
	RSSKB() uint64
}

// osMetrics reads /proc on Linux and asks ps elsewhere.
type osMetrics struct {
	readFile func(path string) ([]byte, error)
	ps       func(field string) (string, error)
}

// newOSMetrics returns metrics of the running process.
func newOSMetrics() osMetrics {
	return osMetrics{readFile: os.ReadFile, ps: psField}
}

// psField runs ps for one field of this process.
func psField(field string) (string, error) {
	out, err := exec.Command("ps", "-o", field, "-p", strconv.Itoa(os.Getpid())).Output()
	return string(out), err
}

// CPUSeconds is the process's CPU time: /proc/self/stat when readable, else ps.
func (m osMetrics) CPUSeconds() float64 {
	if stat, err := m.readFile(procStatPath); err == nil {
		if seconds, ok := parseProcStatCPUSeconds(string(stat)); ok {
			return seconds
		}
	}
	out, err := m.ps("cputime=")
	if err != nil {
		return 0
	}
	return parsePSCpuTime(out)
}

// RSSKB is the process's resident memory from ps, or 0 when ps fails.
func (m osMetrics) RSSKB() uint64 {
	out, err := m.ps("rss=")
	if err != nil {
		return 0
	}
	return parsePSRSSKB(out)
}

// parseProcStatCPUSeconds sums utime and stime of a /proc/<pid>/stat line, read after the
// command name's closing parenthesis (which may itself contain spaces or parentheses).
func parseProcStatCPUSeconds(stat string) (float64, bool) {
	// Find the end of the command name and take the fields after it.
	end := strings.LastIndexByte(stat, ')')
	if end < 0 {
		return 0, false
	}
	fields := strings.Fields(stat[end+1:])
	if len(fields) <= procStatUtimeField+1 {
		return 0, false
	}
	ticks := 0.0
	for _, f := range fields[procStatUtimeField : procStatUtimeField+2] {
		if v, err := strconv.ParseFloat(f, 64); err == nil {
			ticks += v
		}
	}
	return ticks / clockTicksPerSecond, true
}

// parsePSCpuTime parses ps cputime, [[hh:]mm:]ss.cc, as seconds; unparsable parts count 0.
func parsePSCpuTime(out string) float64 {
	// Treat an empty output as zero seconds and parse each colon separated part.
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return 0
	}
	seconds := 0.0
	for _, part := range strings.Split(trimmed, ":") {
		v, err := strconv.ParseFloat(part, 64)
		if err != nil {
			v = 0
		}
		seconds = seconds*secondsPerMinute + v
	}
	return seconds
}

// parsePSRSSKB parses ps rss output in KB, 0 when it isn't a number.
func parsePSRSSKB(out string) uint64 {
	v, err := strconv.ParseUint(strings.TrimSpace(out), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

// ---------- command line ----------

// runMain parses args, runs the benchmark, and returns the process exit code.
func runMain(args []string, stdout, stderr io.Writer) int {
	// Start from the default configuration writing to the given streams.
	cfg := defaultConfig()
	cfg.Out, cfg.ErrOut = stdout, stderr

	// Define the flags that override the configuration.
	flags := flag.NewFlagSet("live", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.IntVar(&cfg.WakeIterations, "wake", cfg.WakeIterations, "messages the wake-to-post phase delivers")
	flags.IntVar(&cfg.FrameCount, "frames", cfg.FrameCount, "frames the 60 fps phase delivers")
	flags.IntVar(&cfg.FrameDots, "dots", cfg.FrameDots, "dots the frames program draws")
	flags.IntVar(&cfg.IdleRuns, "idle", cfg.IdleRuns, "idle live runs to start")
	flags.DurationVar(&cfg.PauseDuration, "pause", cfg.PauseDuration, "how long to measure CPU while paused")

	// Parse flags and reject unexpected positional arguments.
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "live: unexpected arguments: %s\n", strings.Join(flags.Args(), " "))
		return exitUsage
	}
	if err := run(cfg); err != nil {
		fmt.Fprintf(stderr, "live: %v\n", err)
		return exitError
	}
	return exitOK
}

func main() {
	os.Exit(runMain(os.Args[1:], os.Stdout, os.Stderr))
}

// The types satisfy the interfaces their users expect.
var (
	_ mobile.LiveHandler          = (*timingHandler)(nil)
	_ mobile.LiveWarningHandler   = (*timingHandler)(nil)
	_ mobile.LiveGpuCanvasHandler = (*timingHandler)(nil)
	_ core.Engine                 = liveEngine{}
	_ processMetrics              = osMetrics{}
)
