package program

import (
	"time"
)

// CaptureParams holds the metadata passed to snapshot capture.
type CaptureParams struct {
	// Code is the program source text.
	Code string
	// TypeScript reports whether the source is TypeScript.
	TypeScript bool
	// Active is the active run time so far.
	Active time.Duration
	// Carried is the accounting carried over from earlier runs.
	Carried Carried
}
