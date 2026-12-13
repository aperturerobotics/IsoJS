package syntax

// TemplateElem is one static text segment in a template literal.
type TemplateElem struct {
	Cooked    string
	HasCooked bool // false if invalid escape in tagged template
	Raw       string
	Tail      bool
	Span      Span
}
