package reach

// ConvertRequest represents an in-flight value conversion request.
type ConvertRequest struct {
	Kind   ConvertKind
	One    Value
	Values []Value
	Reads  []Value
}
