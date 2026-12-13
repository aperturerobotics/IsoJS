package run

import (
	"time"
)

// Meter counts the work a run has done.
type Meter struct {
	Steps       uint64
	Remaining   *uint64
	CPUStart    time.Time
	HeapBytes   uint64
	MeasureHeap bool
	Resumed     bool
}
