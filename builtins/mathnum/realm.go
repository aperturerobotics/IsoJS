package builtins

// Realm holds the built-in prototypes and standard objects for a VM.
type Realm struct {
	// StringProto is the id of String.prototype.
	StringProto ObjectID
	// NumberProto is the id of Number.prototype.
	NumberProto ObjectID
	// MathObj is the id of the Math object.
	MathObj ObjectID
}
