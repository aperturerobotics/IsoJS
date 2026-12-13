package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// KindNative is a built-in function.
type KindNative struct {
	// F is the built-in implementation, owned by the runtime.
	F NativeFn
	// Data is the value bound to the built-in.
	Data value.Value
	// Name is the atom of the function name.
	Name Atom
	// Length is the function length.
	Length uint8
	// Ctor reports whether the function may be called with new.
	Ctor bool
	// Fast names the built-in a call can evaluate directly, or FastMathNone.
	Fast FastMath
}

func (*KindNative) isKind() {}
