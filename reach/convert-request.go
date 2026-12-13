package reach

// ConvertRequest represents an in-flight value conversion request.
type ConvertRequest struct {
	// Kind selects which of the other fields the request holds.
	Kind ConvertKind
	// One is the value converted by a ConvertOne request.
	One Value
	// Values is the list converted by a ConvertList request.
	Values []Value
	// Reads is the values read by a ConvertRead request.
	Reads []Value
}
