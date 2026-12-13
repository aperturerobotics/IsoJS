package object

// KindGenerator is a generator.
type KindGenerator struct {
	// State is the generator state and its saved frame.
	State GenState
}

func (*KindGenerator) isKind() {}
