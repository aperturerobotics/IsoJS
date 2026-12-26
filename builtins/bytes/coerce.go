package bytes

// This file holds psychoscript's conversions that never call program code
// (builtin_number and builtin_string), which the byte built-ins use for
// element values, lengths and offsets.

import (
	"math"
	"strconv"
	"strings"

	"github.com/aperturerobotics/isojs/builtins/date"
	psstrings "github.com/aperturerobotics/isojs/strings"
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
	switch v.Obj(val.Obj()).Kind {
	case vm.ObjDate:
		return v.DateOf(val).Time, nil
	case vm.ObjNamespace:
		return math.NaN(), nil
	case vm.ObjWrapper:
		return v.ToNumber(v.Unwrap(val))
	}
	s, err := BuiltinString(v, val)
	if err != nil {
		return math.NaN(), err
	}
	return v.ToNumber(v.StrVal(s))
}

// BuiltinString converts val to text without calling program code, as
// psychoscript's builtin_string: an array joins its elements' texts, a Date
// is its ISO form or "Invalid Date", a RegExp is /source/flags, a typed array
// joins its numbers, a Buffer is its UTF-8, an error is "name: message", a
// URL or URLSearchParams is its own text, and any other object is
// "[object Tag]", a namespace "[object Object]".
func BuiltinString(v *vm.VM, val vm.Value) (string, error) {
	// A primitive converts as usual; each kind of object has a fixed form.
	if val.Kind != vm.KindObj {
		return v.ToString(val)
	}
	id := val.Obj()
	obj := v.Obj(id)
	switch obj.Kind {
	case vm.ObjArray:
		return arrayText(v, id)
	case vm.ObjDate:
		if t := v.DateOf(val).Time; !math.IsNaN(t) {
			return date.ISOString(t), nil
		}
		return "Invalid Date", nil
	case vm.ObjBytes:
		if s, ok := bytesText(v, val); ok {
			return s, nil
		}
	case vm.ObjError:
		return errorText(v, id), nil
	case vm.ObjNamespace:
		return "[object Object]", nil
	case vm.ObjWrapper:
		return v.ToString(v.Unwrap(val))
	}

	// A RegExp, URL or URLSearchParams payload carries its own text.
	switch d := obj.Data().(type) {
	case regExpParts:
		src, flags := d.RegExpParts()
		return "/" + src + "/" + flags, nil
	case vm.Texted:
		return d.JSText(v), nil
	}
	return "[object " + v.TagOf(val) + "]", nil
}

// regExpParts is the RegExp payload's source as VM text and its flags; the
// RegExp built-in implements it.
type regExpParts interface {
	// RegExpParts returns the source as VM text and the canonical flags.
	RegExpParts() (source, flags string)
}

// arrayText joins array id's elements' BuiltinString texts with commas, an
// undefined or null element empty, failing past the string limit.
func arrayText(v *vm.VM, id vm.Id) (string, error) {
	// Densify as psychoscript's builtin_string does, whose refusal of a
	// sparse array past the limit reads "Invalid array length.", then read
	// the elements, holes through the prototype chain, and join them.
	if err := v.Densify(id); err != nil {
		return "", err
	}
	items, err := ArrayItems(v, id)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for i, it := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		if it.IsNullish() {
			continue
		}
		s, err := BuiltinString(v, it)
		if err != nil {
			return "", err
		}
		b.WriteString(s)
		if b.Len() > vm.MaxStringLen {
			return "", v.ThrowRangeError("Invalid string length")
		}
	}
	return b.String(), nil
}

// bytesText is the text of a typed array, Buffer or Uint8 array; ok is false
// for an ArrayBuffer or DataView, which have no elements.
func bytesText(v *vm.VM, val vm.Value) (string, bool) {
	// Pick the form by element type: numbers, a Buffer's UTF-8, or bytes.
	bb, _ := AsBytes(v, val)
	switch {
	case !bb.Elem.HasElements():
		return "", false
	case bb.Elem != ElemU8:
		return JoinNums(v, bb, ","), true
	case bb.Buffer:
		return ExternalText(psstrings.LossyUTF8(bb.Data(v))), true
	}
	return JoinBytes(bb.Data(v), ","), true
}

// errorText is error id's "name: message", either part alone when the other
// is empty, from own or inherited string name and message.
func errorText(v *vm.VM, id vm.Id) string {
	// A missing or non-string name is "Error" and a message is "".
	name, msg := "Error", ""
	if n := v.GetObj(id, v.Names.Name); n.Kind == vm.KindStr {
		name = v.Text(n.Str())
	}
	if m := v.GetObj(id, v.Names.Message); m.Kind == vm.KindStr {
		msg = v.Text(m.Str())
	}

	// Join the parts, dropping an empty one.
	switch {
	case msg == "":
		return name
	case name == "":
		return msg
	}
	return name + ": " + msg
}

// ExternalText is host text as VM text: a literal U+10FFFF is doubled.
func ExternalText(s string) string {
	if !vm.HasMark(s) {
		return s
	}
	return strings.ReplaceAll(s, string(vm.LoneSurrogateMark), string(vm.LoneSurrogateMark)+string(vm.LoneSurrogateMark))
}

// ArrayItems returns array id's elements, a hole read through the
// prototype chain, after checking the length, a sparse array's included,
// against the array limit and making the array dense, as Buffer does.
func ArrayItems(v *vm.VM, id vm.Id) ([]vm.Value, error) {
	// Refuse an array past the limit, densify it, then read each element.
	if v.ArrayLen(id) > v.MaxArrayLength() {
		return nil, v.ThrowRangeError("Invalid array length")
	}
	if err := v.Densify(id); err != nil {
		return nil, err
	}
	items := v.Obj(id).Items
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
