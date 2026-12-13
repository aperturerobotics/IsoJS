package object

// KindDate is a Date's time value.
type KindDate struct {
	// Time is the time value in milliseconds.
	Time float64
}

func (*KindDate) isKind() {}
