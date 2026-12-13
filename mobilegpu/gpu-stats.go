package mobilegpu

// GpuStats tracks presentation counts and timing for diagnostics and tests.
type GpuStats struct {
	PresentedCount uint64
	TotalMicros    float64
}
