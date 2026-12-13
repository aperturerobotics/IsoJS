package run

// Restored is what a saved state says about the run it came from.
type Restored struct {
	// Code is the program text of the saved run.
	Code string
	// TypeScript is true when the saved source is TypeScript.
	TypeScript bool
	// LineOffset is the number of prepended wrapper lines the saved run subtracts
	// from reported lines.
	LineOffset uint32
	// RunID is the saved run's id.
	RunID string
	// Metadata is the saved run's metadata.
	Metadata Data
	// Hosts is the hosts id of the runtime that saved the state.
	Hosts string
	// Limits are the limits the saved run had.
	Limits Limits
	// Steps is the step count the saved run had reached.
	Steps uint64
}
