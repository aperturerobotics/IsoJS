package object

// KindBytes is an ArrayBuffer or typed array view.
type KindBytes struct {
	// Data holds the buffer or view.
	Data *Payload
}

func (*KindBytes) isKind() {}
