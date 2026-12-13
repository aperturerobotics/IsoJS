package snapshot

import (
	"time"
)

// Capture carries run-level context required beyond the VM to capture a Snapshot.
type Capture struct {
	// Code is the program source text.
	Code string
	// TypeScript reports whether Code is TypeScript.
	TypeScript bool
	// Program is the compiled program.
	Program *Program
	// Active is the active execution time consumed so far.
	Active time.Duration
	// Carried is the execution time carried over from earlier runs.
	Carried Carried
}
