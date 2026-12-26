package vm

import "testing"

func BenchmarkProxyCheckKeysSmall(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	target := v.NewObject()
	keys := []Atom{
		v.Atoms.Intern("a"),
		v.Atoms.Intern("b"),
		v.Atoms.Intern("c"),
		v.Atoms.Intern("d"),
	}
	for i, k := range keys {
		v.Define(target, k, NumValue(float64(i)))
	}
	pd := &ProxyData{Target: target}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := v.checkKeys(pd, keys); err != nil {
			b.Fatal(err)
		}
	}
}
