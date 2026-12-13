package object

// KindCross is a crossing to the host in progress.
type KindCross struct {
	// Data holds the crossing state.
	Data *Payload
}

func (*KindCross) isKind() {}
