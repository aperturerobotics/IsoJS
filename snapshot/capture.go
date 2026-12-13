package snapshot

import (
	"time"
)

// Capture carries run-level context required beyond the VM to capture a Snapshot.
type Capture struct {
	Code       string
	TypeScript bool
	Program    *Program
	Active     time.Duration
	Carried    Carried
}
