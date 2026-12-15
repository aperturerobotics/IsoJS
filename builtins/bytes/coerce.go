package bytes

// This file holds psychoscript's conversions that never call program code
// (builtin_number and builtin_string), which the byte built-ins use for
// element values, lengths and offsets.

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/vm"
)

// BuiltinNumber is ToNumber without calling program code, as psychoscript's
// builtin_number: a Date gives its time value and any other object the
// number of its BuiltinString text.
func BuiltinNumber(v *vm.VM, val vm.Value) (float64, error) {
	// A primitive converts as usual; a Date and a namespace have fixed numbers.
	if val.Kind != vm.KindObj {
		return v.ToNumber(val)
	}
	switch v.Obj(val.Obj).Kind {
	case vm.ObjDate:
		return v.DateOf(val).Time, nil
	case vm.ObjNamespace:
		return math.NaN(), nil
	}
	s, ok, err := BuiltinString(v, val)
	if err != nil || !ok {
		return math.NaN(), err
	}
	return v.ToNumber(v.StrVal(s))
}

// BuiltinString is the text of an object without calling program code,
// for the kinds whose text can be a number: an array joins its elements'
// texts, a typed array its numbers, a Buffer its UTF-8, and an error is
// "name: message". It reports false for the kinds whose text is never a
// number.
func BuiltinString(v *vm.VM, val vm.Value) (string, bool, error) {
	if val.Kind != vm.KindObj {
		s, err := v.ToString(val)
		return s, true, err
	}
	id := val.Obj
	switch v.Obj(id).Kind {
	case vm.ObjArray:
		items, err := ArrayItems(v, id)
		if err != nil {
			return "", false, err
		}
		var b strings.Builder
		for i, it := range items {
			if i > 0 {
				b.WriteByte(',')
			}
			if it.IsNullish() {
				continue
			}
			s, ok, err := BuiltinString(v, it)
			if err != nil {
				return "", false, err
			}
			if !ok {
				s = "[object]"
			}
			b.WriteString(s)
			if b.Len() > vm.MaxStringLen {
				return "", false, v.ThrowRangeError("Invalid string length")
			}
		}
		return b.String(), true, nil
	case vm.ObjBytes:
		bb, _ := AsBytes(v, val)
		switch {
		case !bb.Elem.HasElements():
			return "", false, nil
		case bb.Elem != ElemU8:
			return JoinNums(v, bb, ","), true, nil
		case bb.Buffer:
			return ExternalText(LossyUTF8(bb.Data(v))), true, nil
		}
		return JoinBytes(bb.Data(v), ","), true, nil
	case vm.ObjHost:
		if t, ok := v.Obj(id).Data().(vm.Texted); ok {
			return t.JSText(v), true, nil
		}
	case vm.ObjError:
		name, msg := "Error", ""
		if n := v.GetObj(id, v.Names.Name); n.Kind == vm.KindStr {
			name = v.Text(n.Str)
		}
		if m := v.GetObj(id, v.Names.Message); m.Kind == vm.KindStr {
			msg = v.Text(m.Str)
		}
		switch {
		case msg == "":
			return name, true, nil
		case name == "":
			return msg, true, nil
		}
		return name + ": " + msg, true, nil
	}
	return "", false, nil
}

// LossyUTF8 decodes data, replacing each maximal invalid subpart with
// U+FFFD, as Rust's String::from_utf8_lossy does.
func LossyUTF8(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	var b strings.Builder
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		if r != utf8.RuneError || size > 1 {
			b.Write(data[i : i+size])
			i += size
			continue
		}
		b.WriteRune(utf8.RuneError)
		i += invalidSubpartLen(data[i:])
	}
	return b.String()
}

// invalidSubpartLen is the length of the maximal subpart of the invalid
// sequence at the start of s: its lead byte and the continuation bytes that
// could still begin a valid sequence.
func invalidSubpartLen(s []byte) int {
	// The lead byte fixes how many continuation bytes may follow and the range of the first.
	lo, hi := byte(0x80), byte(0xBF)
	need := 0
	switch c := s[0]; {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c == 0xE0:
		need, lo = 2, 0xA0
	case c == 0xED:
		need, hi = 2, 0x9F
	case c >= 0xE1 && c <= 0xEF:
		need = 2
	case c == 0xF0:
		need, lo = 3, 0x90
	case c >= 0xF1 && c <= 0xF3:
		need = 3
	case c == 0xF4:
		need, hi = 3, 0x8F
	default:
		return 1
	}
	n := 1
	for n <= need && n < len(s) && s[n] >= lo && s[n] <= hi {
		n++
		lo, hi = 0x80, 0xBF
	}
	return n
}

// ExternalText is host text as VM text: a literal U+10FFFF is doubled.
func ExternalText(s string) string {
	if !vm.HasMark(s) {
		return s
	}
	return strings.ReplaceAll(s, string(vm.LoneSurrogateMark), string(vm.LoneSurrogateMark)+string(vm.LoneSurrogateMark))
}

// ArrayItems returns array id's elements, a hole read through the
// prototype chain, after checking the length against the array limit.
func ArrayItems(v *vm.VM, id vm.Id) ([]vm.Value, error) {
	// Refuse an array past the limit, then read each element.
	items := v.Obj(id).Items
	if len(items) > vm.MaxArrayItems {
		return nil, v.ThrowRangeError("Invalid array length")
	}
	out := make([]vm.Value, len(items))
	for i, it := range items {
		if it.Kind == vm.KindUninit {
			x, err := v.Get(id, v.Atoms.Intern(strconv.Itoa(i)))
			if err != nil {
				return nil, err
			}
			it = x
		}
		out[i] = it
	}
	return out, nil
}
