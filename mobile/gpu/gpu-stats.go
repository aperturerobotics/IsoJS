package gpu

// GpuStats is a run's GPU work so far: batches replayed and canvases presented, with their
// time in microseconds.
type GpuStats struct {
	// Batches counts the batches replayed.
	Batches uint64
	// ReplayUs is the total replay time in microseconds.
	ReplayUs float64
	// ReplayMaxUs is the longest single replay in microseconds.
	ReplayMaxUs float64
	// Presents counts the canvas frames presented.
	Presents uint64
	// PresentUs is the total present time in microseconds.
	PresentUs float64
	// PresentMaxUs is the longest single present in microseconds.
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
