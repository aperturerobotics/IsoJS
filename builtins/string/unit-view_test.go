package strbuiltin

import (
	"fmt"
	"math/rand/v2"
	"testing"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

// TestUnitViewMatchesText runs each character access body on random
// strings, ASCII and not, with surrogate pairs and lone surrogates, at
// every position from before the start to past the end, reading the
// receiver live and as the text ltext converts it to, and checks the results agree. Reads
// alternate between two strings so the table's unit cache is replaced
// between calls.
func TestUnitViewMatchesText(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	v := jsvm.New(jsvm.RunHost{}, jsvm.Limits{}, jsvm.NewStrings())
	show := func(r jsvm.Value, err error) string {
		if err != nil {
			return "error " + err.Error()
		}
		if r.Kind == jsvm.KindStr {
			t, _ := ltext(v, r)
			return fmt.Sprintf("str %q", t)
		}
		return fmt.Sprintf("%v %v", r.Kind, r.Num)
	}
	pick := [][]uint16{{'a'}, {'z', '0'}, {0xE9}, {0x4E2D}, {0xD83D, 0xDE00}, {0xD83D}, {0xDE00}}
	for range 400 {
		var texts [2]string
		var ids [2]jsvm.StrID
		for k := range texts {
			var us []uint16
			ascii := rng.IntN(2) == 0
			for range rng.IntN(12) {
				p := pick[rng.IntN(len(pick))]
				if ascii {
					p = pick[rng.IntN(2)]
				}
				us = append(us, p...)
			}
			ids[k] = lstr(v, fromUnits(us)).Str
			texts[k], _ = ltext(v, jsvm.Value{Kind: jsvm.KindStr, Str: ids[k]})
		}
		for name, body := range unitBodies {
			for i := -3; i <= len16(texts[0])+2; i++ {
				for k := range texts {
					args := []jsvm.Value{jsvm.NumVal(float64(i))}
					live := show(body(v, unitView{v: v, id: ids[k], live: true}, args))
					text := show(body(v, unitView{s: texts[k]}, args))
					if live != text {
						t.Fatalf("%s(%d) on %q: live %s, text %s", name, i, texts[k], live, text)
					}
				}
			}
		}
	}
}
