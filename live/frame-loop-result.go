package live

// FrameLoopResult captures latency and CPU measurements from the 60 fps benchmark.
type FrameLoopResult struct {
	Stats       LatencyStats
	WallSeconds float64
	CPUSeconds  float64
	PausedCPU   float64
}
