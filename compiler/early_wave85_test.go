package compiler

import "testing"

func BenchmarkCheckEarlyNestedLabels(b *testing.B) {
	src := "a: for (let i = 0; i < 1; i++) { b: for (let j = 0; j < 1; j++) { c: for (let k = 0; k < 1; k++) { d: { break a; } } } }"
	p := newParser(src, false, false, false)
	prog, err := p.parseProgram()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if pe, se := checkEarly(prog, src, false, nil); pe != nil || se != nil {
			b.Fatalf("unexpected err: %v %v", pe, se)
		}
	}
}
