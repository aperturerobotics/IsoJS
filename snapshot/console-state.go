package snapshot

// ConsoleState holds console counters, timers, and indentation.
type ConsoleState struct {
	Counts map[string]uint32
	Timers map[string]float64
	Indent uint32
}
