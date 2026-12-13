package bytecode

// IC stores inline cache slots for property/method lookups in a FuncProto.
type IC struct {
	// Slots holds one cache entry per inline cache site.
	Slots []uint64
}

// NewIC allocates an inline cache with n slots.
func NewIC(n int) IC {
	if n == 0 {
		return IC{}
	}
	return IC{Slots: make([]uint64, n)}
}
