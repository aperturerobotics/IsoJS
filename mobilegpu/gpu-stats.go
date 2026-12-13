package mobilegpu

// GpuStats tracks presentation counts and timing for diagnostics and tests.
type GpuStats struct {
	// PresentedCount is how many frames were presented.
	PresentedCount uint64
	// TotalMicros is the total time spent presenting them, in microseconds.
	TotalMicros float64
}
