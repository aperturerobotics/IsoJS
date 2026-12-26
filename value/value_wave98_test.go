package value

import "testing"

func BenchmarkValueStringMix(b *testing.B) {
	vals := []Value{
		{Kind: KindBool, Bool: true},
		{Kind: KindBool, Bool: false},
		{Kind: KindNum, Num: 42.5},
		{Kind: KindStr, Str: 1234},
		{Kind: KindObj, Obj: 567},
		{Kind: KindSym, Sym: 89},
		{Kind: KindBig, Big: 12},
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, v := range vals {
			if len(v.String()) == 0 {
				b.Fatal("empty")
			}
		}
	}
}

func BenchmarkValueStringBool(b *testing.B) {
	v := Value{Kind: KindBool, Bool: true}
	b.ReportAllocs()
	for b.Loop() {
		if s := v.String(); len(s) == 0 {
			b.Fatal("empty")
		}
	}
}

func TestValueStringWave98(t *testing.T) {
	cases := []struct {
		v    Value
		want string
	}{
		{Value{Kind: KindUndef}, "Undef"},
		{Value{Kind: KindNull}, "Null"},
		{Value{Kind: KindBool, Bool: true}, "Bool(true)"},
		{Value{Kind: KindBool, Bool: false}, "Bool(false)"},
		{Value{Kind: KindNum, Num: 42.5}, "Num(42.5)"},
		{Value{Kind: KindStr, Str: 1234}, "Str(1234)"},
		{Value{Kind: KindObj, Obj: 567}, "Obj(567)"},
		{Value{Kind: KindSym, Sym: 89}, "Sym(89)"},
		{Value{Kind: KindBig, Big: 12}, "Big(12)"},
		{Value{Kind: KindUninit}, "Uninit"},
	}
	for _, tc := range cases {
		if got := tc.v.String(); got != tc.want {
			t.Fatalf("%#v: got %q, want %q", tc.v, got, tc.want)
		}
	}
}
