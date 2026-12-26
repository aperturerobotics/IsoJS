// Package live benchmarks and measures a live program message loop,
// frame pacing, pause behavior, and idle resident memory.
package live

import (
	"strconv"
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
		return "Unknown(" + strconv.Itoa(int(k)) + ")"
	}
}

// LiveHandler receives asynchronous callbacks from a running live program.
type LiveHandler interface {
	// OnPostsBytes receives a batch of posted messages as raw bytes.
	OnPostsBytes(messages [][]byte)
	// OnPosts receives a batch of posted messages as JSON strings.
	OnPosts(messagesJSON []string)
	// OnWarning receives a warning raised by the program.
	OnWarning(message string)
	// OnGpuCanvas receives the new state of a GPU canvas, where a nil key is the
	// default canvas.
	OnGpuCanvas(key *string, state GpuCanvasState)
	// OnExit receives the final exit of the run.
	OnExit(exit LiveExit)
}

// LiveRun controls an active live program instance.
type LiveRun interface {
	// Deliver queues a JSON message for the program.
	Deliver(messageJSON string) error
	// Pause pauses the run.
	Pause() error
	// Stop stops the run and waits for it to finish.
	Stop()
}

// Program is a compiled script that can start one or more live runs.
type Program interface {
	// StartLive starts a live run with the given input and handler.
	StartLive(inputJSON string, handler LiveHandler, options LiveOptions) (LiveRun, error)
}

// ProgramCompiler compiles script source into a runnable Program.
type ProgramCompiler func(source string, inputGlobal string) (Program, error)
