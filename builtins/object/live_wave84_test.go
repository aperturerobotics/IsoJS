package object

import (
	"strings"
	"testing"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

func BenchmarkOwnEntriesStringASCII200(b *testing.B) {
	v := jsvm.NewDefault()
	s := v.StrVal(strings.Repeat("abcdefghij", 20))
	b.ReportAllocs()
	for b.Loop() {
		keys, vals, err := ownEntries(v, s, nil, nil)
		if err != nil || len(keys) != 200 || len(vals) != 200 {
			b.Fatalf("unexpected len=%d err=%v", len(keys), err)
		}
	}
}
