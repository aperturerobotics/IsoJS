package snapshot

// ConsoleState holds console counters, timers, and indentation.
type ConsoleState struct {
	// Counts holds the console.count counters by label.
	Counts map[string]uint32
	// Timers holds the console.time start times by label.
	Timers map[string]float64
	// Indent is the current console.group nesting depth.
	Indent uint32
}
