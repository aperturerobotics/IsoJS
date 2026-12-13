package foundation

import (
	"errors"
)

// DisabledRandom refuses every randomness request with a configured error message.
type DisabledRandom struct {
	message string
}

// NewDisabledRandom constructs a DisabledRandom whose calls fail with message.
func NewDisabledRandom(message string) DisabledRandom {
	return DisabledRandom{message: message}
}

// FillBytes always fails with the configured error message.
func (r DisabledRandom) FillBytes(_ []byte) error {
	return errors.New(r.message)
}

// NextFloat64 always fails with the configured error message.
func (r DisabledRandom) NextFloat64() (float64, error) {
	return 0, errors.New(r.message)
}
