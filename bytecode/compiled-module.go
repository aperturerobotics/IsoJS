package bytecode

import (
	psstrings "github.com/aperturerobotics/isojs/strings"
)

// CompiledModule bundles a compiled program with its delta string table and source.
type CompiledModule struct {
	Program Program
	Atoms   *psstrings.ModuleStrings
	Source  ModuleSource
}

// ToBytes serializes m into the PSBC binary format.
func (m *CompiledModule) ToBytes() ([]byte, error) { return EncodeModule(m) }
