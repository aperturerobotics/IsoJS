package syntax

// ParseOptions configures JavaScript/TypeScript parsing behavior.
type ParseOptions struct {
	TypeScript                 bool
	AllowReturnOutsideFunction bool
	Module                     bool
}
