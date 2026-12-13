package object

// KindIterHelper is an iterator helper.
type KindIterHelper struct {
	// Data holds the helper state.
	Data *Payload
}

func (*KindIterHelper) isKind() {}
