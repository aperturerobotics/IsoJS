package strbuiltin

import (
	"fmt"
	"slices"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

// unitBody is a character access method's body, reading its receiver's
// code units through a unitView.
type unitBody func(v *jsvm.Vm, u unitView, args []jsvm.Value) (jsvm.Value, error)

// unitBodies are the methods that read single code units by index.
var unitBodies = map[string]unitBody{
	"charAt":      lCharAt,
	"at":          lAt,
	"charCodeAt":  lCharCodeAt,
	"codePointAt": lCodePointAt,
}

// unitView reads the code units of a String method's receiver. A live view
// reads a VM string by id through the table's measured length and unit
// cache, so a loop over the units costs O(1) a read; otherwise it reads the
// converted text s, which costs O(i) a read.
type unitView struct {
	v    *jsvm.Vm
	id   jsvm.StrID
	s    string
	live bool
}

// at returns the code unit at the integer position i, if it is in range.
func (u unitView) at(i float64) (uint16, bool) {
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
	if !u.live {
		return len16(u.s)
	}
	return u.v.Atoms.UnitCount(u.id)
}

// unitMethod adapts body to a host method. A string receiver with only
// primitive arguments converts nothing and charges no fuel on the general
// path, so it reads the receiver live without copying its text; any other
// call takes strMethod's conversions and reads the converted text.
func unitMethod(name string, body unitBody) jsvm.HostFn {
	general := strMethod(name, func(v *jsvm.Vm, _ *jsvm.Conversions, s string, args []jsvm.Value) (jsvm.Value, error) {
		return body(v, unitView{s: s}, args)
	})
	if body == nil {
		panic(fmt.Sprintf("strbuiltin: %s has no unit body", name))
	}
	return func(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, self jsvm.Id) (jsvm.Value, error) {
		// Read a primitive receiver live when no argument can convert.
		if this.Kind != jsvm.KindStr || slices.ContainsFunc(args, func(a jsvm.Value) bool { return a.Kind == jsvm.KindObj }) {
			return general(v, this, args, self)
		}
		var c jsvm.Conversions
		r, err := body(v, unitView{v: v, id: this.Str, live: true}, args)
		c.Finish(v, err)
		return r, err
	}
}
