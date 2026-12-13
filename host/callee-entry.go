package host

// CalleeEntry names the callee of the call or new instruction at PC, as
// errors show it ("o.f", "f(...)").
type CalleeEntry struct {
	PC   uint32
	Name string
}
