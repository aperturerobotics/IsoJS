// Package live benchmarks and measures a live program message loop,
// frame pacing, pause behavior, and idle resident memory.
package live

import (
	"fmt"
	"io"
	"os"
	"time"
)

// GpuCanvasState holds GPU canvas state reported by a live program run.
type GpuCanvasState struct{}

// LiveExitKind classifies how a live program run terminated.
type LiveExitKind int

const (
	// LiveExitStopped indicates the run was stopped by the host.
	LiveExitStopped LiveExitKind = iota
	// LiveExitCompleted indicates the program finished normally.
	LiveExitCompleted
	// LiveExitFailed indicates the program exited with an error.
	LiveExitFailed
)

// String returns a human-readable label for the exit kind.
func (k LiveExitKind) String() string {
	switch k {
	case LiveExitStopped:
		return "Stopped"
	case LiveExitCompleted:
		return "Completed"
	case LiveExitFailed:
		return "Failed"
	default:
		return fmt.Sprintf("Unknown(%d)", int(k))
	}
}

// LiveExit describes the termination reason for a live program run.
type LiveExit struct {
	Kind   LiveExitKind
	Detail string
}

// String formats the exit reason for diagnostic logging.
func (e LiveExit) String() string {
	if e.Detail == "" {
		return e.Kind.String()
	}
	return fmt.Sprintf("%s(%s)", e.Kind.String(), e.Detail)
}

// LiveOptions configures a live program run.
type LiveOptions struct{}

// LiveHandler receives asynchronous callbacks from a running live program.
type LiveHandler interface {
	OnPostsBytes(messages [][]byte)
	OnPosts(messagesJSON []string)
	OnWarning(message string)
	OnGpuCanvas(key *string, state GpuCanvasState)
	OnExit(exit LiveExit)
}

// LiveRun controls an active live program instance.
type LiveRun interface {
	Deliver(messageJSON string) error
	Pause() error
	Stop()
}

// Program is a compiled script that can start one or more live runs.
type Program interface {
	StartLive(inputJSON string, handler LiveHandler, options LiveOptions) (LiveRun, error)
}

// ProgramCompiler compiles script source into a runnable Program.
type ProgramCompiler func(source string, inputGlobal string) (Program, error)

// TimingHandler records the arrival timestamp of each batch of posted messages.
type TimingHandler struct {
	posts  chan time.Time
	now    func() time.Time
	errOut io.Writer
}

// NewTimingHandler creates a TimingHandler and its timestamp receive channel.
func NewTimingHandler(bufferSize int, now func() time.Time, errOut io.Writer) (*TimingHandler, <-chan time.Time) {
	// Normalize optional defaults so callers can pass zero values safely.
	if bufferSize < 1 {
		bufferSize = 1
	}
	if now == nil {
		now = time.Now
	}
	if errOut == nil {
		errOut = os.Stderr
	}

	// Allocate the buffered timestamp channel shared with the benchmark loop.
	ch := make(chan time.Time, bufferSize)
	return &TimingHandler{
		posts:  ch,
		now:    now,
		errOut: errOut,
	}, ch
}

// OnPostsBytes ignores raw binary post batches.
func (h *TimingHandler) OnPostsBytes(_ [][]byte) {}

// OnPosts records the current timestamp when a JSON post batch arrives.
func (h *TimingHandler) OnPosts(_ []string) {
	select {
	case h.posts <- h.now():
	default:
	}
}

// OnWarning writes runtime warnings to the configured error writer.
func (h *TimingHandler) OnWarning(message string) {
	fmt.Fprintf(h.errOut, "warning: %s\n", message)
}

// OnGpuCanvas ignores GPU canvas updates.
func (h *TimingHandler) OnGpuCanvas(_ *string, _ GpuCanvasState) {}

// OnExit logs unexpected exit statuses to the configured error writer.
func (h *TimingHandler) OnExit(exit LiveExit) {
	if exit.Kind != LiveExitStopped {
		fmt.Fprintf(h.errOut, "exit: %s\n", exit.String())
	}
}
