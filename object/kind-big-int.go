package object

// KindBigInt is a BigInt's integer, never reachable as an object.
type KindBigInt struct {
	// Num holds the integer.
	Num *Payload
}

func (*KindBigInt) isKind() {}
