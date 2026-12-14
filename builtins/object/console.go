package object

// ConsoleState holds per-VM console counters, timers, and group indentation.
type ConsoleState struct {
	// Counts maps console.count labels to their current counts.
	Counts map[string]float64
	// Timers maps console.time labels to their start times in milliseconds.
	Timers map[string]float64
	// Indent is the prefix added by console.group nesting.
	Indent string
}
