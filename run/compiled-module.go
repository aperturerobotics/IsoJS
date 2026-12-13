package run

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/fnv"
)

// CompiledModule holds an immutable compiled named module safe for concurrent reuse.
type CompiledModule struct {
	source  *ModuleSource
	program *Program
	atoms   ModuleStrings
}

// Name returns the module's name shown in stack traces.
func (m *CompiledModule) Name() string {
	return m.source.Name
}

// Code returns the module's source text.
func (m *CompiledModule) Code() string {
	return m.source.Code
}

// IsTypeScript reports whether the module was compiled in erasable TypeScript mode.
func (m *CompiledModule) IsTypeScript() bool {
	return m.source.TypeScript
}

// LineOffset returns the number of prepended wrapper lines subtracted from reported locations.
func (m *CompiledModule) LineOffset() uint32 {
	return m.source.LineOffset
}

// String formats a compact debug representation of the compiled module.
func (m *CompiledModule) String() string {
	return fmt.Sprintf("CompiledModule{name: %q, bytes: %d}", m.source.Name, len(m.source.Code))
}

// ToBytes encodes the compiled module into a versioned, checksummed binary representation.
func (m *CompiledModule) ToBytes() []byte {
	// Encode module source metadata into the payload buffer.
	var payload bytes.Buffer
	writeString(&payload, m.source.Name)
	writeString(&payload, m.source.Code)
	writeBool(&payload, m.source.TypeScript)
	_ = binary.Write(&payload, binary.LittleEndian, m.source.LineOffset)

	// Encode interned module strings.
	_ = binary.Write(&payload, binary.LittleEndian, uint32(len(m.atoms.Entries)))
	for _, s := range m.atoms.Entries {
		writeString(&payload, s)
	}

	// Encode program entry, globals, and prototypes.
	_ = binary.Write(&payload, binary.LittleEndian, uint32(m.program.Entry))
	_ = binary.Write(&payload, binary.LittleEndian, uint32(len(m.program.Globals)))
	for _, g := range m.program.Globals {
		_ = binary.Write(&payload, binary.LittleEndian, uint32(g))
	}
	_ = binary.Write(&payload, binary.LittleEndian, uint32(len(m.program.Protos)))
	for _, pr := range m.program.Protos {
		writeProto(&payload, pr)
	}

	// Prefix header: magic(4) + version(4) + fnv64(8) + payload.
	h := fnv.New64a()
	_, _ = h.Write(payload.Bytes())
	sum := h.Sum64()

	// Write the header and then the payload into one pre-sized buffer.
	var out bytes.Buffer
	out.Grow(16 + payload.Len())
	out.WriteString(psbcMagic)
	_ = binary.Write(&out, binary.LittleEndian, psbcVersion)
	_ = binary.Write(&out, binary.LittleEndian, sum)
	out.Write(payload.Bytes())
	return out.Bytes()
}
