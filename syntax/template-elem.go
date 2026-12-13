package syntax

// TemplateElem is one static text segment in a template literal.
type TemplateElem struct {
	// Cooked is the template string with escapes decoded.
	Cooked string
	// HasCooked reports whether Cooked is defined.
	HasCooked bool
	// Raw is the template text before escape decoding.
	Raw string
	// Tail reports whether this is the final template element.
	Tail bool
	// Span is the source range covered by the node.
	Span Span
}
