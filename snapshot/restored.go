package snapshot

import (
	"time"
)

// Restored contains the validated header metadata of a Snapshot ready to resume.
type Restored struct {
	Code       string
	TypeScript bool
	LineOffset uint32
	RunID      string
	HasRunID   bool
	Metadata   Data
	Hosts      string
	Limits     Limits
	Steps      uint64
	Active     time.Duration
	Carried    Carried
}
