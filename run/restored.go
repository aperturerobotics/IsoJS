package run

// Restored is what a saved state says about the run it came from.
type Restored struct {
	Code       string
	TypeScript bool
	LineOffset uint32
	RunID      string
	Metadata   Data
	Hosts      string
	Limits     Limits
	Steps      uint64
}
