package object

// KindHeaders is a Headers object.
type KindHeaders struct {
	// Data holds the header list.
	Data *HeaderList
}

func (*KindHeaders) isKind() {}
