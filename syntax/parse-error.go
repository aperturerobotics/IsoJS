package syntax

// ParseError describes a syntax error encountered during lexing or parsing.
type ParseError struct {
	Message string
	Offset  uint32
}

func (e *ParseError) Error() string {
	return e.Message
}
