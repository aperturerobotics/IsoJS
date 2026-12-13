package modules

// CompiledModule holds a compiled module's bytecode and metadata.
type CompiledModule struct {
	// Name is the name of the module.
	Name string
	// Code is the source code the module was compiled from.
	Code string
	// TypeScript is whether the source is TypeScript.
	TypeScript bool
	// LineOffset is the number of lines added before the source, which are
	// subtracted when a position is reported.
	LineOffset uint32
	// Bytes is the module serialized in the .psbc format, when it is held.
	Bytes []byte
}

// ToBytes serializes the compiled module into a portable .psbc byte slice.
func (m CompiledModule) ToBytes() []byte {
	if len(m.Bytes) > 0 {
		cp := make([]byte, len(m.Bytes))
		copy(cp, m.Bytes)
		return cp
	}
	return encodeCompiledModule(m)
}
