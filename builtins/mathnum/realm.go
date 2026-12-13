package builtins

// Realm holds the built-in prototypes and standard objects for a VM.
type Realm struct {
	StringProto ObjectID
	NumberProto ObjectID
	MathObj     ObjectID
}
