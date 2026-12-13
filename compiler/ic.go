package compiler

// Ic stores inline-cache slot indices allocated for a prototype.
type Ic struct {
	// Slots holds one cache entry per property-access instruction, indexed by the slot number assigned in the code.
	Slots []uint32
}
