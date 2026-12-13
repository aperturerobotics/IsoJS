package object

// KindAsyncGenerator is an async generator.
type KindAsyncGenerator struct {
	// Gen holds the async generator state.
	Gen *AsyncGen
}

func (*KindAsyncGenerator) isKind() {}
