package live

// Summary aggregates the results of all three benchmark phases.
type Summary struct {
	WakeStats    LatencyStats
	FrameResult  FrameLoopResult
	IdleKBPerRun uint64
}
