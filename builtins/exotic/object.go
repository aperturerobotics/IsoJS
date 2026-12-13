package exotic

// Object is a heap-allocated object header.
type Object struct {
	// Kind selects the internal representation of the object.
	Kind Kind
	// DateMillis is the time value in milliseconds, used when Kind is KindDate.
	DateMillis float64
}
