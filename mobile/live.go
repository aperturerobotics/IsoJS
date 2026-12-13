package mobile

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/aperturerobotics/isojs/core"
	"github.com/aperturerobotics/isojs/mobile/gpu"
)

// LiveExit describes why a LiveRun terminated.
type LiveExit uint8

const (
	// LiveExitCompleted is a program that returned.
	LiveExitCompleted LiveExit = iota
	// LiveExitInterrupted is a run the app stopped.
	LiveExitInterrupted
	// LiveExitFailed is a program that failed, or went over its slice budget.
	LiveExitFailed
)

// liveInboxSize is how many delivered messages a live run holds before Deliver refuses more.
const liveInboxSize = 16

// defaultSliceBudgetMs is the slice budget of LiveOptions that leave it 0.
const defaultSliceBudgetMs = 50

// maxSliceBudgetMs caps LiveOptions.SliceBudgetMs at one year, far inside time.Duration's
// int64 nanoseconds.
const maxSliceBudgetMs = 365 * 24 * 60 * 60 * 1000

// hostWatchPollInterval is the minimum interval Watch reschedules while host code is running.
const hostWatchPollInterval = 5 * time.Millisecond

// maxSleepDuration caps a single sleep timer to avoid int64 time.Duration overflow.
const maxSleepDuration = time.Duration(math.MaxInt64)

// snapshotFormat names the bytes LiveRun.Snapshot returns.
const (
	snapshotFormat  = "isojs-live"
	snapshotVersion = 1
)

// errInterrupted is what a host call fails with once the run is stopping: the program
// unwinds, and the run reports why it stopped rather than this error.
var errInterrupted = core.Failure{Kind: "Interrupted", Message: "the live run was interrupted"}

// LiveHandler receives lifecycle and post callbacks from a running LiveRun, on the run's
// goroutine. OnPosts gets the JSON posts of one wake-up of the program together, as a JSON
// array, as soon as it waits again; with an encoder, OnPostsBytes gets each post's bytes
// instead. OnExit is called once, after the last posts.
type LiveHandler interface {
	// OnPosts receives the JSON posts of one wake-up of the program.
	OnPosts(postsJSON string)
	// OnPostsBytes receives the bytes of one encoded post.
	OnPostsBytes(postsBytes []byte)
	// OnExit is told once how the run exited and, when it failed, why.
	OnExit(exit LiveExit, err *IsoJSError)
}

// LiveWarningHandler is a LiveHandler that is also told of warnings: a fetch the run's
// capability denied (once, as the program gets its error).
type LiveWarningHandler interface {
	// OnWarning receives a warning of the run.
	OnWarning(message string)
}

// LiveGpuCanvasHandler is a LiveHandler that is also told of its GPU canvases' states: the
// canvas key, or nil for every GPU canvas of the run.
type LiveGpuCanvasHandler interface {
	// OnGpuCanvas receives the state of the run's GPU canvas key, or of every GPU
	// canvas when key is nil.
	OnGpuCanvas(key *string, state gpu.GpuCanvasState)
}

// LiveOptions configures a LiveRun started by Program.StartLive.
type LiveOptions struct {
	// HTTPSHosts is the https capability: the hosts __host.fetch may reach (exact names, "*."
	// suffixes, "*" for any, optionally with ":port"). Nil denies every fetch.
	HTTPSHosts []string
	// MaxHeapBytes caps the run's heap.
	MaxHeapBytes *uint64
	// ProgramLines identifies the program's own lines within the source.
	ProgramLines *ProgramLines
	// SliceBudgetMs is the longest the program may compute without waiting on its host; past
	// it the run ends with ErrorSliceBudget at its next host call. 0 means 50.
	SliceBudgetMs uint64
	// AllowLocalNetwork lets fetch also reach loopback, private and link-local addresses, and
	// plain http: to them, still only for HTTPSHosts (dev mode).
	AllowLocalNetwork bool
}

func (o LiveOptions) sliceBudgetMs() uint64 {
	if o.SliceBudgetMs == 0 {
		return defaultSliceBudgetMs
	}
	return o.SliceBudgetMs
}

// gpuContext is a LiveContext as gpu.LiveContext, whose Deliver reports nothing.
type gpuContext struct {
	LiveContext
}

// Deliver delivers message to the run and reports nothing.
func (g gpuContext) Deliver(message core.HostValue) {
	g.LiveContext.Deliver(message)
}

// why is what ended a run early, in the order it was asked.
type why uint8

const (
	whyNone why = iota
	whyOverrun
	whyStop
)

// fetchSlot is one fetch's result, filled by its worker.
type fetchSlot struct {
	done   bool
	value  core.HostValue
	reject *FetchRejection
	denied string
}

// StartLiveRun validates inputJSON and launches a compiled program on a dedicated goroutine.
func StartLiveRun(
	compiled core.Compiled,
	inputName string,
	inputJSON string,
	handler LiveHandler,
	options LiveOptions,
	transport FetchTransport,
	encoder *ValueEncoder,
) (*LiveRun, *IsoJSError) {
	// Parse the initial input upfront so invalid JSON fails synchronously before starting.
	parsedInput, err := ParseInput(inputJSON)
	if err != nil {
		return nil, &IsoJSError{
			Kind:       ErrorInvalidInput,
			ReasonText: fmt.Sprintf("the input isn't JSON: %v", err),
		}
	}
	run := newLiveRun(compiled, inputName, inputJSON, parsedInput, handler, options, transport, encoder)
	go run.loop()
	return run, nil
}

// RestoreLiveRun continues a run from the bytes of LiveRun.Snapshot, with the compiled
// program, input name and encoder it started with. Its input, running time, pending sleeps
// and encoder state come back; the program runs again from its start, and its first receive
// gets {type: "resumed", pausedMs} with the time since it paused. Messages delivered but not
// yet received don't come back. Bytes that aren't a snapshot fail with ErrorSnapshot.
func RestoreLiveRun(
	snapshot []byte,
	compiled core.Compiled,
	inputName string,
	handler LiveHandler,
	options LiveOptions,
	transport FetchTransport,
	encoder *ValueEncoder,
) (*LiveRun, *IsoJSError) {
	// Decode the snapshot and its input.
	state, perr := decodeSnapshot(snapshot)
	if perr != nil {
		return nil, perr
	}
	parsedInput, err := ParseInput(state.Input)
	if err != nil {
		return nil, snapshotError(fmt.Sprintf("the snapshot's input isn't JSON: %v", err))
	}

	// Rebuild the run with its saved clock and pending sleeps.
	run := newLiveRun(compiled, inputName, state.Input, parsedInput, handler, options, transport, encoder)
	run.offsetMs = state.Clock
	for key, deadline := range state.Sleeps {
		run.sleeps[key] = deadline
	}

	// Load the encoder's saved state.
	if run.posts != nil && len(state.Encoder) > 0 {
		saved, err := ParseInput(string(state.Encoder))
		if err != nil {
			return nil, snapshotError(fmt.Sprintf("the snapshot's encoder state isn't JSON: %v", err))
		}
		run.posts.Load(core.Data{Value: saved})
	}

	// Greet the program with the time since the pause and start it.
	run.greet(math.Max(0, wallMs()-state.PausedAt))
	go run.loop()
	return run, nil
}

func newLiveRun(
	compiled core.Compiled,
	inputName string,
	inputJSON string,
	input core.HostValue,
	handler LiveHandler,
	options LiveOptions,
	transport FetchTransport,
	encoder *ValueEncoder,
) *LiveRun {
	// Make the run's context, hint reporter and run state.
	ctx, cancel := context.WithCancel(context.Background())
	reporter, _ := handler.(HintReporter)
	run := &LiveRun{
		compiled:  compiled,
		inputName: inputName,
		inputJSON: inputJSON,
		input:     input,
		handler:   handler,
		options:   options,
		transport: transport,
		encoder:   encoder,
		budget:    NewFetchBudget(),
		hint:      NewHintSession(reporter),
		ctx:       ctx,
		cancel:    cancel,
		done:      make(chan struct{}),
		wake:      make(chan struct{}),
		sleeps:    map[string]float64{},
		base:      time.Now(),
	}

	// The encoder's posts start with the run, so the app can attach surfaces at once.
	if encoder != nil {
		run.posts = encoder.Live(LiveContext{run: run})
		run.surfaces = run.posts.Surfaces()
	}
	return run
}

// ---------- host functions ----------

// ---------- time, waking and pause ----------

// ---------- slices ----------

// sliceBudget converts a slice budget in milliseconds to a Duration, clamped to
// maxSliceBudgetMs so the multiply cannot wrap negative and now.Add(budget) stays in range.
func sliceBudget(ms uint64) time.Duration {
	return time.Duration(min(ms, maxSliceBudgetMs)) * time.Millisecond
}

// ---------- the app's calls ----------

// snapshotState is what LiveRun.Snapshot keeps: the run's input (JSON), running time,
// when it paused (wall ms), its pending sleeps' deadlines in running time, and its encoder's
// Save.
type snapshotState struct {
	// Format is the name of the snapshot format.
	Format string `json:"format"`
	// Version is the version of the snapshot format.
	Version int `json:"version"`
	// Input is the run's input as JSON.
	Input string `json:"input"`
	// Clock is the run's running time in milliseconds.
	Clock float64 `json:"clock"`
	// PausedAt is the wall time the run paused at in milliseconds.
	PausedAt float64 `json:"pausedAt"`
	// Sleeps holds the pending sleeps' deadlines in running time, by sleep.
	Sleeps map[string]float64 `json:"sleeps"`
	// Encoder is the encoder's saved state as JSON.
	Encoder json.RawMessage `json:"encoder,omitempty"`
}

func decodeSnapshot(snapshot []byte) (*snapshotState, *IsoJSError) {
	// Decode the bytes and check their format and version.
	var state snapshotState
	if err := json.Unmarshal(snapshot, &state); err != nil {
		return nil, snapshotError(fmt.Sprintf("the bytes aren't a live run's snapshot: %v", err))
	}
	if state.Format != snapshotFormat {
		return nil, snapshotError("the bytes aren't a live run's snapshot")
	}
	if state.Version != snapshotVersion {
		return nil, snapshotError(fmt.Sprintf("the snapshot's version %d isn't %d", state.Version, snapshotVersion))
	}
	return &state, nil
}

func ended() *IsoJSError {
	return &IsoJSError{Kind: ErrorInvalidState, ReasonText: "the run has ended"}
}

func snapshotError(reason string) *IsoJSError {
	return &IsoJSError{Kind: ErrorSnapshot, ReasonText: reason}
}

func sleepDuration(remainingMs float64) time.Duration {
	if remainingMs <= 0 || math.IsNaN(remainingMs) {
		return 0
	}
	ns := remainingMs * float64(time.Millisecond)
	if math.IsInf(ns, 1) || ns >= float64(maxSleepDuration) {
		return maxSleepDuration
	}
	return time.Duration(ns)
}

func wallMs() float64 {
	return float64(time.Now().UnixNano()) / float64(time.Millisecond)
}
