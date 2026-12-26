package strbuiltin

import (
	"slices"
	"strings"
	"unicode/utf8"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

// unitBody is the body of a method that reads its receiver by code unit
// position, reading it through a unitView.
type unitBody func(v *jsvm.Vm, u unitView, args []jsvm.Value) (jsvm.Value, error)

// unitBodies are the methods that read their receiver by code unit
// position.
var unitBodies = map[string]unitBody{
	"charAt":      lCharAt,
	"at":          lAt,
	"charCodeAt":  lCharCodeAt,
	"codePointAt": lCodePointAt,
	"slice":       lSlice,
	"substring":   lSubstring,
	"substr":      lSubstr,
	"indexOf":     lIndexOf,
	"lastIndexOf": lLastIndexOf,
	"includes":    lIncludes,
	"startsWith":  lStartsWith,
	"endsWith":    lEndsWith,
}

// unitView reads the code units of a String method's receiver. A live view
// reads a VM string by id through the table's measured length, ASCII flag
// and unit cache, so a call costs what it reads or returns rather than the
// receiver's length; otherwise it measures the converted text s on each
// call.
type unitView struct {
	v    *jsvm.Vm
	id   jsvm.StrID
	s    string
	live bool
	// own reports that id is the receiver's own string, whose text is the
	// view's. A flag rather than the receiver value keeps the view, passed
	// by value to every unit method, at its size.
	own bool
	// asc reports that a text view's s is all ASCII, as the string table
	// measured it, so the view reads it by byte without scanning it.
	asc bool
}

// recvView returns the view of string receiver this for a call that
// converts nothing: ASCII text as a text view of its flat text, read from
// the table once rather than on every length, flag and text read, and any
// other text live through the table.
func recvView(v *jsvm.Vm, this jsvm.Value) unitView {
	id := this.Str()
	if s, ok := v.Atoms.ASCIIText(id); ok {
		return unitView{v: v, id: id, s: s, own: true, asc: true}
	}
	return unitView{v: v, id: id, live: true, own: true}
}

// at returns the code unit at the integer position i, if it is in range.
func (u unitView) at(i float64) (uint16, bool) {
	if u.asc {
		if i < 0 || i >= float64(len(u.s)) {
			return 0, false
		}
		return uint16(u.s[int(i)]), true
	}
	if !u.live {
		return unitAt(u.s, i)
	}
	if i < 0 || i >= float64(u.v.Atoms.UnitCount(u.id)) {
		return 0, false
	}
	return u.v.Atoms.UnitAt(u.id, int(i))
}

// len returns the receiver's length in code units.
func (u unitView) len() int {
	if u.asc {
		return len(u.s)
	}
	if !u.live {
		return len16(u.s)
	}
	return u.v.Atoms.UnitCount(u.id)
}

// ascii reports whether the receiver is all ASCII, so a unit position is
// a byte offset into text.
func (u unitView) ascii() bool {
	if !u.live {
		return u.asc || isASCII(u.s)
	}
	return u.v.Atoms.ASCII(u.id)
}

// text returns the receiver as WTF-8.
func (u unitView) text() string {
	if !u.live {
		return u.s
	}
	s := u.v.Atoms.Get(u.id)
	if u.ascii() {
		return s
	}
	return wtfText(s)
}

// units returns the receiver's code units, which the caller must not
// modify.
func (u unitView) units() []uint16 {
	// An ASCII view keeps its id, so its units come from the table's
	// cache as a live view's do rather than decoded per call.
	if !u.live && !u.asc {
		return units(u.s)
	}
	return u.v.Atoms.Units(u.id)
}

// slice returns units [start, end) as WTF-8, splitting a surrogate pair at
// either bound into lone surrogates.
func (u unitView) slice(start, end int) string {
	switch {
	case start >= end:
		return ""
	case u.asc:
		return u.s[start:end]
	case !u.live:
		return slice16(u.s, start, end)
	case u.ascii():
		return u.text()[start:end]
	}
	return fromUnits(u.units()[start:end])
}

// sliceVal is slice as a string value of v. A range of up to 21 units of a live
// non-ASCII string holding no surrogate is encoded as UTF-8 on the stack and
// copied into the string table's text block; any other range takes slice's
// text, whose surrogates need converting to the VM's marks.
func (u unitView) sliceVal(v *jsvm.Vm, start, end int) jsvm.Value {
	// An ASCII range is its bytes, stored as measured ASCII so neither
	// the mark scans nor a later length read pass over it; another text
	// view or empty range takes slice. Only a non-ASCII live range of 21
	// units, at most three bytes each, is encoded on the stack.
	switch {
	case start >= end:
		return lstr(v, "")
	case u.asc:
		return v.ASCIIStringVal(u.s[start:end])
	case !u.live:
		return lstr(v, u.slice(start, end))
	case u.ascii():
		return v.ASCIIStringVal(u.text()[start:end])
	case end-start > 21:
		if val, ok := v.SliceVal(u.id, start, end); ok {
			return val
		}
		return lstr(v, fromUnits(u.units()[start:end]))
	}

	// Encode each unit, leaving a range with a surrogate to slice.
	var buf [64]byte
	out := buf[:0]
	for _, c := range u.units()[start:end] {
		if isSurrogate(rune(c)) {
			return lstr(v, fromUnits(u.units()[start:end]))
		}
		out = utf8.AppendRune(out, rune(c))
	}
	return v.BytesVal(out)
}

// whole reports that units start to end cover the whole of a string
// receiver n units long, so a slice of them is the receiver itself, as
// psychoscript's slice_str (string.rs 633) returns it.
func (u unitView) whole(start, end, n int) bool {
	return u.own && start <= 0 && end >= n
}

// find returns the first unit position at or after from where needle
// occurs, or -1. ASCII text searches bytes; other text compares units.
func (u unitView) find(needle string, from int) int {
	// Search units unless both sides are ASCII, then search bytes past from.
	if !u.ascii() || !isASCII(needle) {
		return indexUnits(u.units(), units(needle), from)
	}
	hay := u.text()
	if from > len(hay) {
		return -1
	}
	if i := strings.Index(hay[from:], needle); i >= 0 {
		return from + i
	}
	return -1
}

// rfind returns the last unit position at or before from where needle
// occurs, or -1. ASCII text searches bytes; other text compares units
// backward from the start.
func (u unitView) rfind(needle string, from int) int {
	// A negative start finds nothing.
	if from < 0 {
		return -1
	}
	if u.ascii() && isASCII(needle) {
		hay := u.text()
		if len(needle) > len(hay) {
			return -1
		}
		limit := min(from, len(hay)-len(needle)) + len(needle)
		return strings.LastIndex(hay[:limit], needle)
	}

	// Compare units backward from the last start that fits.
	h, n := u.units(), units(needle)
	if len(n) > len(h) {
		return -1
	}
	if len(n) == 0 {
		return min(from, len(h))
	}
	first := n[0]
	for i := min(from, len(h)-len(n)); i >= 0; i-- {
		if h[i] == first && slices.Equal(h[i:i+len(n)], n) {
			return i
		}
	}
	return -1
}

// unitMethod adapts body to a host method. A string receiver with only
// primitive arguments converts nothing and charges no fuel on the general
// path, so it reads the receiver live without copying its text; any other
// call takes strMethod's conversions and reads the converted text. The
// returned function borrows its arguments: only the general path can call
// another function, so it owns a copy of them first.
func unitMethod(name string, body unitBody) jsvm.HostFn {
	general := strMethod(name, func(v *jsvm.Vm, _ jsvm.Conversions, recv jsvm.Value, s string, args []jsvm.Value) (jsvm.Value, error) {
		u := unitView{s: s}
		if recv.Kind == jsvm.KindStr {
			u.id, u.own = recv.Str(), true
		}
		return body(v, u, args)
	})
	if body == nil {
		panic("strbuiltin: " + name + " has no unit body")
	}
	return func(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, self jsvm.Id) (jsvm.Value, error) {
		// Read a primitive receiver live when no argument can convert.
		if this.Kind != jsvm.KindStr {
			return general(v, this, v.OwnArgs(args), self)
		}
		for i := range args {
			if args[i].Kind == jsvm.KindObj {
				return general(v, this, v.OwnArgs(args), self)
			}
		}
		var c jsvm.Conversions
		r, err := body(v, recvView(v, this), args)
		c.Finish(v, err)
		return r, err
	}
}
