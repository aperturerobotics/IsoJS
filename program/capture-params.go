package program

import (
	"time"
)

// CaptureParams holds the metadata passed to snapshot capture.
type CaptureParams struct {
	Code       string
	TypeScript bool
	Active     time.Duration
	Carried    Carried
}
