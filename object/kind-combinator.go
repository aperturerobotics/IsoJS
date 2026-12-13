package object

// KindCombinator is the shared state of a Promise.all-family combinator.
type KindCombinator struct {
	// Combinator holds the combinator progress.
	Combinator *Combinator
}

func (*KindCombinator) isKind() {}
