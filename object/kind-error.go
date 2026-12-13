package object

// KindError is an error object and the failure it carries, if any.
type KindError struct {
	// Failure is the carried failure, or nil.
	Failure *Failure
}

func (*KindError) isKind() {}
