package object

// KindRegExp is a regular expression.
type KindRegExp struct {
	// Data holds the compiled expression.
	Data *Payload
}

func (*KindRegExp) isKind() {}
