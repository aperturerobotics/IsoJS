package live

// Summary aggregates the results of all three benchmark phases.
type Summary struct {
	// WakeStats holds the wake to post latencies.
	WakeStats LatencyStats
	// FrameResult holds the frame loop measurements.
	FrameResult FrameLoopResult
	// IdleKBPerRun is the memory used per idle run in kilobytes.
	IdleKBPerRun uint64
}
