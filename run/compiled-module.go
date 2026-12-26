package run

import (
	"bytes"
	"encoding/binary"
	"strconv"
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
	return "CompiledModule{name: " + strconv.Quote(m.source.Name) + ", bytes: " + strconv.Itoa(len(m.source.Code)) + "}"
}

func writeU32(b *bytes.Buffer, v uint32) {
	var buf [4]byte
	binary.LittleEndian.PutUint32(buf[:], v)
	b.Write(buf[:])
}

func fnv64aBytes(data []byte) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	h := uint64(offset64)
	for _, c := range data {
		h ^= uint64(c)
		h *= prime64
	}
	return h
}

// ToBytes encodes the compiled module into a versioned, checksummed binary representation.
func (m *CompiledModule) ToBytes() []byte {
	// Pre-size one output buffer with a 16-byte header placeholder so the payload
	// is written and hashed in place without a second copy.
	est := 16 + 4 + len(m.source.Name) + 4 + len(m.source.Code) + 1 + 4 + 4 + 8 + 4*len(m.program.Globals) + 4
	for _, s := range m.atoms.Entries {
		est += 4 + len(s)
	}
	for _, pr := range m.program.Protos {
		est += 28 + 16*len(pr.Code)
	}
	var out bytes.Buffer
	out.Grow(est)
	var hdr [16]byte
	out.Write(hdr[:])

	// Encode module source metadata.
	writeString(&out, m.source.Name)
	writeString(&out, m.source.Code)
	writeBool(&out, m.source.TypeScript)
	writeU32(&out, m.source.LineOffset)

	// Encode interned module strings.
	writeU32(&out, uint32(len(m.atoms.Entries)))
	for _, s := range m.atoms.Entries {
		writeString(&out, s)
	}

	// Encode program entry, globals, and prototypes.
	writeU32(&out, uint32(m.program.Entry))
	writeU32(&out, uint32(len(m.program.Globals)))
	for _, g := range m.program.Globals {
		writeU32(&out, uint32(g))
	}
	writeU32(&out, uint32(len(m.program.Protos)))
	for _, pr := range m.program.Protos {
		writeProto(&out, pr)
	}

	// Fill header in place: magic(4) + version(4) + fnv64a(8).
	raw := out.Bytes()
	sum := fnv64aBytes(raw[16:])
	copy(raw[0:4], psbcMagic)
	binary.LittleEndian.PutUint32(raw[4:8], psbcVersion)
	binary.LittleEndian.PutUint64(raw[8:16], sum)
	return raw
}
