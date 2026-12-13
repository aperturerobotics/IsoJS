package snapshot

import (
	"time"
)

// Carried tracks accumulated CPU and slice durations across suspend/resume.
type Carried struct {
	// Stretch is the time consumed in the current uninterrupted stretch.
	Stretch time.Duration
	// StretchTotal is the total time of all completed stretches.
	StretchTotal time.Duration
	// Total is the total elapsed time including waits.
	Total time.Duration
	// Waited is the time spent waiting on the host.
	Waited time.Duration
}
