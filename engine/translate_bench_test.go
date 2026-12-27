package engine

import (
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkTranslateProgram(b *testing.B) {
	unit := "function calc(obj, arr) { let s = obj.alpha + obj.beta + obj.gamma; for (let i = 0; i < arr.length; i++) { s += arr[i].value + obj.alpha; } return s; }\n"
	src := strings.Repeat(unit, 30)
	atoms := compiler.NewStrings()
	prog, cerr := compiler.Compile(src, false, atoms)
	if cerr != nil {
		b.Fatalf("Compile failed: %v", cerr)
	}
	v := vm.New(vm.RunHost{}, vm.Limits{}, vm.NewStrings())
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		vp, err := TranslateProgram(v, prog, atoms)
		if err != nil || vp == nil {
			b.Fatalf("TranslateProgram failed: %v", err)
		}
	}
}
