package syntax

// ParseError describes a syntax error encountered during lexing or parsing.
type ParseError struct {
	// Message is the human-readable error description.
	Message string
	// Offset is the source byte offset of the error.
	Offset uint32
}

// Error implements the error interface by formatting the message and offset.
func (e *ParseError) Error() string {
	return e.Message
}
