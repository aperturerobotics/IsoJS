package live

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// EchoScript forwards every received host message back to the host.
const EchoScript = "while (true) __host.post(await __host.receive())"

// FramesScript draws a background rectangle and orbiting dots for each frame message.
const FramesScript = `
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

const (
	// DefaultInputGlobal is the global function name used to read program input.
	DefaultInputGlobal = "__input"
	// DefaultWakeIterations is the number of echo round-trips measured.
	DefaultWakeIterations = 2000
	// DefaultWakeInterval is the pause between wake-to-post deliveries.
	DefaultWakeInterval = 500 * time.Microsecond
	// DefaultReceiveTimeout is the maximum time to wait for a posted batch.
	DefaultReceiveTimeout = time.Second
	// DefaultFrameCount is the number of frames delivered in the 60 fps loop.
	DefaultFrameCount = 600
	// DefaultFrameRateHz is the target pacing rate for the frame loop.
	DefaultFrameRateHz = 60.0
	// DefaultFrameDeltaSeconds is the nominal frame delta passed in frame messages.
	DefaultFrameDeltaSeconds = 0.0167
	// DefaultFrameWidth is the logical canvas width in pixels.
	DefaultFrameWidth = 360
	// DefaultFrameHeight is the logical canvas height in pixels.
	DefaultFrameHeight = 160
	// DefaultFrameScale is the display scale factor passed in frame messages.
	DefaultFrameScale = 3
	// DefaultFrameDots is the number of animated circles drawn per frame.
	DefaultFrameDots = 48
	// DefaultPauseDuration is how long the frame run remains paused while measuring CPU.
	DefaultPauseDuration = 2 * time.Second
	// DefaultIdleRuns is the number of idle live runs created to estimate memory per run.
	DefaultIdleRuns = 100
	// DefaultIdleBeforeDelay is the settling delay before measuring baseline RSS.
	DefaultIdleBeforeDelay = 100 * time.Millisecond
	// DefaultIdleAfterDelay is the settling delay after spawning idle runs.
	DefaultIdleAfterDelay = 200 * time.Millisecond

	percentMultiplier = 100.0
	msPerSecond       = 1000.0
	wakeReportLabel   = "wake to post (deliver -> receive -> post -> on_posts)"
	frameReportLabel  = "60 fps frame (deliver -> 50 commands posted)"
)

// ErrPostTimeout is returned when a live run does not post within ReceiveTimeout.
var ErrPostTimeout = errors.New("timed out waiting for live post")

// ErrNilCompiler is returned when a nil ProgramCompiler is supplied.
var ErrNilCompiler = errors.New("program compiler must not be nil")

// Config controls benchmark parameters and injectable system dependencies.
type Config struct {
	// InputGlobal names the global that receives the run's input.
	InputGlobal string
	// WakeIterations is how many wake to post latencies are sampled.
	WakeIterations int
	// WakeInterval is the pause between wake samples.
	WakeInterval time.Duration
	// ReceiveTimeout is how long to wait for a post before failing with
	// ErrPostTimeout.
	ReceiveTimeout time.Duration
	// FrameCount is how many frames the frame loop delivers.
	FrameCount int
	// FrameRateHz is the frame rate the loop paces itself at.
	FrameRateHz float64
	// FrameDeltaSeconds is the time delta in seconds sent with each frame.
	FrameDeltaSeconds float64
	// FrameWidth is the frame width sent with each frame.
	FrameWidth int
	// FrameHeight is the frame height sent with each frame.
	FrameHeight int
	// FrameScale is the display scale factor sent with each frame.
	FrameScale int
	// FrameDots is how many animated circles are drawn per frame.
	FrameDots int
	// PauseDuration is how long the frame run stays paused while CPU is measured.
	PauseDuration time.Duration
	// IdleRuns is how many idle live runs are created to estimate memory per run.
	IdleRuns int
	// IdleBeforeDelay is how long to wait before measuring the idle runs.
	IdleBeforeDelay time.Duration
	// IdleAfterDelay is how long to wait after creating the idle runs before
	// measuring again.
	IdleAfterDelay time.Duration
	// Metrics supplies the CPU and memory measurements.
	Metrics ProcessMetrics
	// Now returns the current time.
	Now func() time.Time
	// Sleep pauses for the given duration.
	Sleep func(time.Duration)
	// Out receives the report output.
	Out io.Writer
	// ErrOut receives progress and error output.
	ErrOut io.Writer
}

// DefaultConfig returns the standard live benchmark configuration.
func DefaultConfig() Config {
	return Config{
		InputGlobal:       DefaultInputGlobal,
		WakeIterations:    DefaultWakeIterations,
		WakeInterval:      DefaultWakeInterval,
		ReceiveTimeout:    DefaultReceiveTimeout,
		FrameCount:        DefaultFrameCount,
		FrameRateHz:       DefaultFrameRateHz,
		FrameDeltaSeconds: DefaultFrameDeltaSeconds,
		FrameWidth:        DefaultFrameWidth,
		FrameHeight:       DefaultFrameHeight,
		FrameScale:        DefaultFrameScale,
		FrameDots:         DefaultFrameDots,
		PauseDuration:     DefaultPauseDuration,
		IdleRuns:          DefaultIdleRuns,
		IdleBeforeDelay:   DefaultIdleBeforeDelay,
		IdleAfterDelay:    DefaultIdleAfterDelay,
		Metrics:           OSMetrics{},
		Now:               time.Now,
		Sleep:             time.Sleep,
		Out:               os.Stdout,
		ErrOut:            os.Stderr,
	}
}

func (c Config) normalized() Config {
	// Fill in zero-valued dependencies and parameters with defaults.
	if c.InputGlobal == "" {
		c.InputGlobal = DefaultInputGlobal
	}
	if c.ReceiveTimeout <= 0 {
		c.ReceiveTimeout = DefaultReceiveTimeout
	}
	if c.FrameRateHz <= 0 {
		c.FrameRateHz = DefaultFrameRateHz
	}

	// Fill in injectable runtime hooks with standard OS implementations.
	if c.Metrics == nil {
		c.Metrics = OSMetrics{}
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Sleep == nil {
		c.Sleep = time.Sleep
	}
	if c.Out == nil {
		c.Out = os.Stdout
	}
	if c.ErrOut == nil {
		c.ErrOut = os.Stderr
	}
	return c
}

// RunWakeToPost measures deliver-to-post round-trip latency using EchoScript.
func RunWakeToPost(cfg Config, compile ProgramCompiler) (LatencyStats, error) {
	// Validate compiler and normalize runtime hooks.
	if compile == nil {
		return LatencyStats{}, ErrNilCompiler
	}
	cfg = cfg.normalized()

	// Compile and start the echo program.
	prog, err := compile(EchoScript, cfg.InputGlobal)
	if err != nil {
		return LatencyStats{}, fmt.Errorf("compile echo program: %w", err)
	}
	handler, posts := NewTimingHandler(1, cfg.Now, cfg.ErrOut)
	echo, err := prog.StartLive("null", handler, LiveOptions{})
	if err != nil {
		return LatencyStats{}, fmt.Errorf("start echo live run: %w", err)
	}
	defer echo.Stop()

	// Deliver messages at the configured interval and record arrival latencies.
	latencies := make([]time.Duration, 0, cfg.WakeIterations)
	for i := 0; i < cfg.WakeIterations; i++ {
		if cfg.WakeInterval > 0 {
			cfg.Sleep(cfg.WakeInterval)
		}
		sent := cfg.Now()
		if err := echo.Deliver(fmt.Sprintf(`{"i":%d}`, i)); err != nil {
			return LatencyStats{}, fmt.Errorf("deliver echo message %d: %w", i, err)
		}
		received, err := receivePost(posts, cfg.ReceiveTimeout)
		if err != nil {
			return LatencyStats{}, fmt.Errorf("await echo post %d: %w", i, err)
		}
		latencies = append(latencies, received.Sub(sent))
	}

	// Summarize and print the wake-to-post report.
	stats, err := SummarizeLatencies(latencies)
	if err != nil {
		return LatencyStats{}, err
	}
	fmt.Fprintln(cfg.Out, FormatReport(wakeReportLabel, stats))
	return stats, nil
}

// RunFrameLoop measures 60 fps frame delivery latency, active CPU usage, and paused CPU usage.
func RunFrameLoop(cfg Config, compile ProgramCompiler) (FrameLoopResult, error) {
	// Validate compiler and normalize runtime hooks.
	if compile == nil {
		return FrameLoopResult{}, ErrNilCompiler
	}
	cfg = cfg.normalized()

	// Compile and start the animated frame program.
	prog, err := compile(FramesScript, cfg.InputGlobal)
	if err != nil {
		return FrameLoopResult{}, fmt.Errorf("compile frames program: %w", err)
	}
	handler, posts := NewTimingHandler(1, cfg.Now, cfg.ErrOut)
	frames, err := prog.StartLive(fmt.Sprintf(`{"dots":%d}`, cfg.FrameDots), handler, LiveOptions{})
	if err != nil {
		return FrameLoopResult{}, fmt.Errorf("start frames live run: %w", err)
	}
	defer frames.Stop()

	// Drive the frame loop at the target frame rate while sampling per-frame latency.
	cpu0 := cfg.Metrics.CPUSeconds()
	start := cfg.Now()
	perFrame := make([]time.Duration, 0, cfg.FrameCount)
	for i := 0; i < cfg.FrameCount; i++ {
		frameTime := float64(i) / cfg.FrameRateHz
		due := start.Add(time.Duration(frameTime * float64(time.Second)))
		if remaining := due.Sub(cfg.Now()); remaining > 0 {
			cfg.Sleep(remaining)
		}
		sent := cfg.Now()
		payload := fmt.Sprintf(
			`{"type":"frame","frame":{"id":"c","t":%g,"dt":%g,"width":%d,"height":%d,"scale":%d,"pointer":null,"dark":true}}`,
			frameTime,
			cfg.FrameDeltaSeconds,
			cfg.FrameWidth,
			cfg.FrameHeight,
			cfg.FrameScale,
		)
		if err := frames.Deliver(payload); err != nil {
			return FrameLoopResult{}, fmt.Errorf("deliver frame %d: %w", i, err)
		}
		received, err := receivePost(posts, cfg.ReceiveTimeout)
		if err != nil {
			return FrameLoopResult{}, fmt.Errorf("await frame post %d: %w", i, err)
		}
		perFrame = append(perFrame, received.Sub(sent))
	}
	wall := cfg.Now().Sub(start).Seconds()
	cpu := cfg.Metrics.CPUSeconds() - cpu0

	// Pause the run and verify CPU usage while paused.
	if err := frames.Pause(); err != nil {
		return FrameLoopResult{}, fmt.Errorf("pause frames run: %w", err)
	}
	pausedCPU0 := cfg.Metrics.CPUSeconds()
	if cfg.PauseDuration > 0 {
		cfg.Sleep(cfg.PauseDuration)
	}
	pausedCPU := cfg.Metrics.CPUSeconds() - pausedCPU0

	// Summarize latency and print active and paused CPU statistics.
	stats, err := SummarizeLatencies(perFrame)
	if err != nil {
		return FrameLoopResult{}, err
	}
	corePercent := 0.0
	if wall > 0 {
		corePercent = (cpu / wall) * percentMultiplier
	}
	msPerFrame := (cpu * msPerSecond) / float64(cfg.FrameCount)
	fmt.Fprintln(cfg.Out, FormatReport(frameReportLabel, stats))
	fmt.Fprintf(
		cfg.Out,
		"60 fps: %.1f%% of one core over %.1f s, %.2f ms CPU per frame (whole process: this loop and the run)\n",
		corePercent,
		wall,
		msPerFrame,
	)
	fmt.Fprintf(
		cfg.Out,
		"paused: %.0f ms of CPU over %.0f s\n",
		pausedCPU*msPerSecond,
		cfg.PauseDuration.Seconds(),
	)

	return FrameLoopResult{
		Stats:       stats,
		WallSeconds: wall,
		CPUSeconds:  cpu,
		PausedCPU:   pausedCPU,
	}, nil
}

// RunIdleMemory estimates resident memory overhead per idle live run waiting in receive.
func RunIdleMemory(cfg Config, compile ProgramCompiler) (uint64, error) {
	// Validate compiler and normalize runtime hooks.
	if compile == nil {
		return 0, ErrNilCompiler
	}
	cfg = cfg.normalized()
	if cfg.IdleRuns <= 0 {
		return 0, fmt.Errorf("idle runs must be positive, got %d", cfg.IdleRuns)
	}

	// Compile the program and sample baseline RSS before spawning idle runs.
	prog, err := compile(FramesScript, cfg.InputGlobal)
	if err != nil {
		return 0, fmt.Errorf("compile idle program: %w", err)
	}
	if cfg.IdleBeforeDelay > 0 {
		cfg.Sleep(cfg.IdleBeforeDelay)
	}
	before := cfg.Metrics.RSSKB()

	// Start the configured number of idle runs and keep them alive until measurement completes.
	runs := make([]LiveRun, 0, cfg.IdleRuns)
	defer func() {
		for _, run := range runs {
			run.Stop()
		}
	}()
	inputJSON := fmt.Sprintf(`{"dots":%d}`, cfg.FrameDots)
	for i := 0; i < cfg.IdleRuns; i++ {
		handler, _ := NewTimingHandler(1, cfg.Now, cfg.ErrOut)
		run, err := prog.StartLive(inputJSON, handler, LiveOptions{})
		if err != nil {
			return 0, fmt.Errorf("start idle run %d: %w", i, err)
		}
		runs = append(runs, run)
	}

	// Sample RSS after settling and report saturating per-run resident memory.
	if cfg.IdleAfterDelay > 0 {
		cfg.Sleep(cfg.IdleAfterDelay)
	}
	after := cfg.Metrics.RSSKB()
	var perRun uint64
	if after > before {
		perRun = (after - before) / uint64(cfg.IdleRuns)
	}
	fmt.Fprintf(
		cfg.Out,
		"idle live run: %d KB resident each (%d runs waiting in receive)\n",
		perRun,
		cfg.IdleRuns,
	)
	return perRun, nil
}

// RunAll executes the wake-to-post, 60 fps frame loop, and idle memory benchmarks in sequence.
func RunAll(cfg Config, compile ProgramCompiler) (Summary, error) {
	// Execute each benchmark phase in order and fail fast on any error.
	wakeStats, err := RunWakeToPost(cfg, compile)
	if err != nil {
		return Summary{}, err
	}
	frameResult, err := RunFrameLoop(cfg, compile)
	if err != nil {
		return Summary{}, err
	}
	idleKB, err := RunIdleMemory(cfg, compile)
	if err != nil {
		return Summary{}, err
	}
	return Summary{
		WakeStats:    wakeStats,
		FrameResult:  frameResult,
		IdleKBPerRun: idleKB,
	}, nil
}

func receivePost(posts <-chan time.Time, timeout time.Duration) (time.Time, error) {
	// Wait for the next posted batch timestamp or return ErrPostTimeout.
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case ts := <-posts:
		return ts, nil
	case <-timer.C:
		return time.Time{}, ErrPostTimeout
	}
}
