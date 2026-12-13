package modules

// CompiledModule holds a compiled module's bytecode and metadata.
type CompiledModule struct {
	Name       string
	Code       string
	TypeScript bool
	LineOffset uint32
	Bytes      []byte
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
