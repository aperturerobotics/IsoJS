package strbuiltin

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

// checkSlice checks that the units and length the table holds for a string
// body returns are the ones its text decodes to.
func checkSlice(t *testing.T, v *jsvm.Vm, body unitBody, name string, id jsvm.StrID, args []jsvm.Value) {
	r, err := body(v, unitView{v: v, id: id, live: true}, args)
	if err != nil || r.Kind != jsvm.KindStr {
		return
	}
	want := jsvm.UnitsOf(v.Text(r.Str()))
	if got := v.Atoms.Units(r.Str()); !slices.Equal(got, want) || v.Atoms.UnitCount(r.Str()) != len(want) {
		t.Fatalf("%s%v: units %x, length %d, want %x", name, args, got, v.Atoms.UnitCount(r.Str()), want)
	}
	if v.Atoms.ASCII(r.Str()) != (len(want) == len(v.Text(r.Str()))) {
		t.Fatalf("%s%v: wrong ASCII flag", name, args)
	}
}

// TestUnitViewMatchesText runs each unit position body on random strings,
// ASCII and not, with surrogate pairs and lone surrogates, with positions
// from before the start to past the end, undefined and NaN, and needles
// ASCII and not, reading the receiver live and as the text ltext converts
// it to, and checks the results agree. Reads alternate between two strings
// so the table's unit cache is replaced between calls. The longer strings
// reach the slices that share their receiver's text.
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
		return fmt.Sprintf("%v %v %v", r.Kind, r.Num, r.Bool)
	}
	pick := [][]uint16{{'a'}, {'z', '0'}, {0xE9}, {0x4E2D}, {0xD83D, 0xDE00}, {0xD83D}, {0xDE00}}
	str := func(ascii bool, max int) jsvm.Value {
		var us []uint16
		for range rng.IntN(max) {
			p := pick[rng.IntN(len(pick))]
			if ascii {
				p = pick[rng.IntN(2)]
			}
			us = append(us, p...)
		}
		return lstr(v, fromUnits(us))
	}
	sizes := [2]int{12, 90}
	for range 300 {
		var texts [2]string
		var ids [2]jsvm.StrID
		for k := range texts {
			ids[k] = str(rng.IntN(2) == 0, sizes[rng.IntN(2)]).Str()
			texts[k], _ = ltext(v, jsvm.StrValue(ids[k]))
		}
		pos := func() jsvm.Value {
			switch rng.IntN(8) {
			case 0:
				return jsvm.UndefVal()
			case 1:
				return jsvm.NumVal(math.NaN())
			case 2:
				return jsvm.NumVal(float64(rng.IntN(30)-15) + 0.5)
			}
			return jsvm.NumVal(float64(rng.IntN(len16(texts[0])+6) - 3))
		}
		for name, body := range unitBodies {
			for range 40 {
				args := []jsvm.Value{pos(), pos()}
				if name == "indexOf" || name == "lastIndexOf" || name == "includes" || name == "startsWith" || name == "endsWith" {
					args[0] = str(rng.IntN(2) == 0, 3)
				}
				args = args[:rng.IntN(3)]
				for k := range texts {
					live := show(body(v, unitView{v: v, id: ids[k], live: true}, args))
					text := show(body(v, unitView{s: texts[k]}, args))
					if live != text {
						t.Fatalf("%s%v on %q: live %s, text %s", name, args, texts[k], live, text)
					}
					checkSlice(t, v, body, name, ids[k], args)
				}
			}
		}
	}
}
