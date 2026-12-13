package object

// KindStorage is a typed array buffer's bytes, never seen by programs.
type KindStorage struct {
	// Bytes holds the buffer contents.
	Bytes []byte
}

func (*KindStorage) isKind() {}
