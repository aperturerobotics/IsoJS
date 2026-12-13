package syntax

// ParseOptions configures JavaScript/TypeScript parsing behavior.
type ParseOptions struct {
	// TypeScript enables erasable TypeScript syntax.
	TypeScript bool
	// AllowReturnOutsideFunction permits return statements at the top level.
	AllowReturnOutsideFunction bool
	// Module parses the source as an ES module.
	Module bool
}
