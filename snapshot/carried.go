package snapshot

import (
	"time"
)

// Carried tracks accumulated CPU and slice durations across suspend/resume.
type Carried struct {
	Stretch      time.Duration
	StretchTotal time.Duration
	Total        time.Duration
	Waited       time.Duration
}
