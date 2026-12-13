package providers

// DisabledClock rejects all time queries with ErrClockDisabled.
type DisabledClock struct{}
