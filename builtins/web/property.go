package web

// Property stores a single own property on a heap object.
type Property struct {
	Key        Atom
	Val        Value
	Enumerable bool
	Getter     NativeFunc
	Setter     NativeFunc
}
