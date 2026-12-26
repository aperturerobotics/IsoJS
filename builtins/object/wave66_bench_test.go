package object

import (
	"strconv"
	"testing"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

func BenchmarkApplyListArrayLike128(b *testing.B) {
	v := jsvm.New(jsvm.RunHost{}, jsvm.Limits{}, jsvm.NewStrings())
	obj := v.NewObject()
	for i := 0; i < 128; i++ {
		v.Define(obj, v.Atoms.Intern(strconv.Itoa(i)), jsvm.NumValue(float64(i)))
	}
	v.Define(obj, v.Names.Length, jsvm.NumValue(128))
	buf := make([]jsvm.Value, 0, 128)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var err error
		buf, err = applyList(v, obj, buf)
		if err != nil {
			b.Fatal(err)
		}
	}
}
