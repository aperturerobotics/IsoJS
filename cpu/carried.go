package cpu

import (
	"time"
)

// Carried holds non-active timing totals saved alongside a suspended run so
// that resuming continues from prior usage rather than zero.
type Carried struct {
	// Stretch is the time used in the stretch that was running at suspension.
	Stretch time.Duration
	// StretchTotal is the total time at the start of that stretch.
	StretchTotal time.Duration
	// Total is the accumulated time used across the whole run.
	Total time.Duration
	// Waited is the time spent waiting on the host.
	Waited time.Duration
}
