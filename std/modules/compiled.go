package modules

// Compiled represents a compiled entry program ready for execution.
type Compiled struct {
	Code       string
	TypeScript bool
	LineOffset uint32
	Hash       string
}
