package gpu

// GpuStats is a run's GPU work so far: batches replayed and canvases presented, with their
// time in microseconds.
type GpuStats struct {
	Batches      uint64
	ReplayUs     float64
	ReplayMaxUs  float64
	Presents     uint64
	PresentUs    float64
	PresentMaxUs float64
}

// Replayed records one replayed GPU batch taking us microseconds.
func (s *GpuStats) Replayed(us float64) {
	s.Batches++
	s.ReplayUs += us
	s.ReplayMaxUs = max(s.ReplayMaxUs, us)
}

// Presented records one presented canvas frame taking us microseconds.
func (s *GpuStats) Presented(us float64) {
	s.Presents++
	s.PresentUs += us
	s.PresentMaxUs = max(s.PresentMaxUs, us)
}
