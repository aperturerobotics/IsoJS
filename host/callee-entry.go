package host

// CalleeEntry names the callee of the call or new instruction at PC, as
// errors show it ("o.f", "f(...)").
type CalleeEntry struct {
	// PC is the instruction index of the call.
	PC uint32
	// Name is the callee's name at that call.
	Name string
}
