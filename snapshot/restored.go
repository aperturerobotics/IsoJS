package snapshot

import (
	"time"
)

// Restored contains the validated header metadata of a Snapshot ready to resume.
type Restored struct {
	// Code is the program source text.
	Code string
	// TypeScript reports whether Code is TypeScript.
	TypeScript bool
	// LineOffset is the number of lines the source is shifted by in reported positions.
	LineOffset uint32
	// RunID is the run identifier recorded in the header.
	RunID string
	// HasRunID reports whether the header recorded a run identifier.
	HasRunID bool
	// Metadata is the run metadata recorded in the header.
	Metadata Data
	// Hosts is the digest of the host globals the snapshot was taken with.
	Hosts string
	// Limits are the execution limits recorded in the header.
	Limits Limits
	// Steps is the number of instructions executed before the snapshot.
	Steps uint64
	// Active is the active execution time consumed before the snapshot.
	Active time.Duration
	// Carried is the execution time carried over from earlier runs.
	Carried Carried
}
