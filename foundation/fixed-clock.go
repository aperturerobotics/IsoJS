package foundation

// FixedClock always returns a fixed instant and time zone, making time deterministic.
type FixedClock struct {
	nowMs       float64
	offsetMs    float64
	designation string
}

// NowMs returns the fixed timestamp.
func (c FixedClock) NowMs() (float64, error) {
	return c.nowMs, nil
}

// UTCOffsetMs returns the fixed offset and designation.
func (c FixedClock) UTCOffsetMs(_ float64) (float64, string) {
	return c.offsetMs, c.designation
}
