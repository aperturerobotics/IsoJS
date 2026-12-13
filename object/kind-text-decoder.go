package object

// KindTextDecoder is a TextDecoder.
type KindTextDecoder struct {
	// Data holds the decoder state.
	Data *Payload
}

func (*KindTextDecoder) isKind() {}
