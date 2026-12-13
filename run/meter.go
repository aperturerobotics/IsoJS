package run

import (
	"time"
)

// Meter counts the work a run has done.
type Meter struct {
	// Steps counts the steps taken, which a restored run starts from.
	Steps uint64
	// Remaining is a count of steps left, which this package does not read.
	Remaining *uint64
	// CPUStart is a start time, which this package does not read.
	CPUStart time.Time
	// HeapBytes is a heap size, which this package does not read.
	HeapBytes uint64
	// MeasureHeap is the setup's heap measuring flag, which this package does not
	// read.
	MeasureHeap bool
	// Resumed is a flag this package does not read.
	Resumed bool
}
