package object

// KindAccessor is an accessor property's getter and setter, never reachable as a value.
type KindAccessor struct {
	// Accessor holds the getter and setter.
	Accessor *Accessor
}

func (*KindAccessor) isKind() {}
