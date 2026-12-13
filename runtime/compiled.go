package runtime

// Compiled represents a pre-compiled program ready to execute in any Runtime.
type Compiled struct {
	Source     string
	TypeScript bool
	LineOffset uint32
}
