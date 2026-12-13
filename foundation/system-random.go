package foundation

// SystemRandom reads cryptographically secure random bytes from the host OS.
type SystemRandom struct{}

// NextFloat64 returns a uniform float64 in [0, 1) from OS random bytes.
func (r SystemRandom) NextFloat64() (float64, error) {
	var buf [8]byte
	if err := r.FillBytes(buf[:]); err != nil {
		return 0, err
	}
	return float64FromRandomBytes(buf), nil
}
