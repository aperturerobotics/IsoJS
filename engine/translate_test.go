package engine

import (
	"testing"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/vm"
)

// TestTranslateProgramBounds verifies that out-of-range opcodes and global
// binding flags return clean errors or zero values without panicking.
func TestTranslateProgramBounds(t *testing.T) {
	// Reject opcodes beyond the dense opCodeTable length with an error.
	atoms := compiler.NewStrings()
	v := vm.New(vm.RunHost{}, vm.Limits{}, vm.NewStrings())
	badOpProg := &compiler.Program{
		Protos: []*compiler.FuncProto{{
			Name: atoms.Intern("<program>"),
			Code: []compiler.Op{{Code: compiler.OpCode(256)}},
		}},
	}
	if _, err := TranslateProgram(v, badOpProg, atoms); err == nil {
		t.Fatalf("TranslateProgram(OpCode(256)) succeeded; want error")
	}

	// Map an out-of-range OpBindGlobal flag to 0 instead of leaking the raw byte.
	badFlagProg := &compiler.Program{
		Protos: []*compiler.FuncProto{{
			Name: atoms.Intern("<program>"),
			Code: []compiler.Op{{Code: compiler.OpBindGlobal, Flags: 99}},
		}},
	}
	vp, err := TranslateProgram(v, badFlagProg, atoms)
	if err != nil {
		t.Fatalf("TranslateProgram(OpBindGlobal Flags=99) failed: %v", err)
	}
	if got := vp.Protos[0].Code[0].Flags; got != 0 {
		t.Fatalf("OpBindGlobal Flags=99 lowered to %d; want 0", got)
	}
}
