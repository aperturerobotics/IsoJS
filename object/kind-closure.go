package object

// KindClosure is a program function.
type KindClosure struct {
	// Closure is the function body and its captured state.
	Closure *Closure
}

func (*KindClosure) isKind() {}
