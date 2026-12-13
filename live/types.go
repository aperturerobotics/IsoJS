// Package live benchmarks and measures a live program message loop,
// frame pacing, pause behavior, and idle resident memory.
package live

import (
	"fmt"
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
