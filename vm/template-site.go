package vm

// TemplateSite holds the cooked and raw strings of a tagged template literal.
type TemplateSite struct {
	// Cooked is the template strings with escapes processed.
	Cooked []string
	// Raw is the template strings as written.
	Raw []string
	// Invalid marks the parts with an invalid escape, which cook to
	// undefined; nil marks none.
	Invalid []bool
}
