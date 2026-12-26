package strbuiltin

import (
	"testing"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

func BenchmarkStringLiveNullishAndNormalizeErrors(b *testing.B) {
	v := jsvm.New(jsvm.RunHost{}, jsvm.Limits{}, jsvm.NewStrings())
	repFn := strMethod("replace", lReplace(false))
	normFn := strMethod("normalize", lNormalize)
	recv := lstr(v, "abc")
	badForm := []jsvm.Value{lstr(v, "BAD")}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := repFn(v, jsvm.NullVal(), nil, 0); err == nil {
			b.Fatal("expected error")
		}
		if _, err := normFn(v, recv, badForm, 0); err == nil {
			b.Fatal("expected error")
		}
	}
}

func TestStringLiveErrorTextWave109(t *testing.T) {
	v := jsvm.New(jsvm.RunHost{}, jsvm.Limits{}, jsvm.NewStrings())
	repFn := strMethod("replace", lReplace(false))
	if _, err := repFn(v, jsvm.NullVal(), nil, 0); err == nil {
		t.Fatal("expected nullish receiver error")
	}
	normFn := strMethod("normalize", lNormalize)
	if _, err := normFn(v, lstr(v, "abc"), []jsvm.Value{lstr(v, "BAD")}, 0); err == nil {
		t.Fatal("expected normalize range error")
	}
}
