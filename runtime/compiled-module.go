package runtime

// CompiledModule represents a pre-compiled synchronous named module.
type CompiledModule struct {
	Name       string
	Source     string
	TypeScript bool
	LineOffset uint32
}
