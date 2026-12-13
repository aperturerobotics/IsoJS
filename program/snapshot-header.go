package program

import (
	"time"
)

// SnapshotHeader stores metadata extracted from a Snapshot before restoring a VM.
type SnapshotHeader struct {
	Code       string
	TypeScript bool
	Active     time.Duration
	Carried    Carried
	IsSession  bool
}
