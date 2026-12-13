package program

import (
	"time"
)

// SnapshotHeader stores metadata extracted from a Snapshot before restoring a VM.
type SnapshotHeader struct {
	// Code is the program source text.
	Code string
	// TypeScript reports whether the source is TypeScript.
	TypeScript bool
	// Active is the active time spent so far.
	Active time.Duration
	// Carried is the accounting carried over from earlier runs.
	Carried Carried
	// IsSession reports whether the run is a session.
	IsSession bool
}
