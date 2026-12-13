package core

// NativeInfo holds metadata for a native function object.
type NativeInfo struct {
	Fn     NativeFunc
	Data   Value
	Name   Atom
	Length uint8
	Ctor   bool
	Fast   FastMath
}
