package live

// FrameLoopResult captures latency and CPU measurements from the 60 fps benchmark.
type FrameLoopResult struct {
	// Stats summarizes the frame latencies.
	Stats LatencyStats
	// WallSeconds is the wall clock time of the frame loop in seconds.
	WallSeconds float64
	// CPUSeconds is the CPU time used by the frame loop in seconds.
	CPUSeconds float64
	// PausedCPU is the CPU time used while the run was paused in seconds.
	PausedCPU float64
}
