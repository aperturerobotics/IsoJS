package mobile

// Frame holds the per-frame metrics delivered to a live widget without JSON serialization.
type Frame struct {
	T          float64
	DT         float64
	Width      float64
	Height     float64
	Scale      float64
	Pointer    *Pointer
	Dark       bool
	Fullscreen bool
	Close      *CloseRect
}
