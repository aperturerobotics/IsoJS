package bytecode

import (
	psstrings "github.com/aperturerobotics/isojs/strings"
)

// CompiledModule bundles a compiled program with its delta string table and source.
type CompiledModule struct {
	// Program is the compiled bytecode.
	Program Program
	// Atoms is the string table the program adds to the base image.
	Atoms *psstrings.ModuleStrings
	// Source is the source the program was compiled from.
	Source ModuleSource
}

// ToBytes serializes m into the PSBC binary format.
func (m *CompiledModule) ToBytes() ([]byte, error) { return EncodeModule(m) }
