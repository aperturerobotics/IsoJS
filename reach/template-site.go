package reach

// TemplateSite holds cooked and raw string values for a tagged template literal.
type TemplateSite struct {
	// Cooked is the cooked strings, where nil marks an invalid escape.
	Cooked []*Value
	// Raw is the raw strings.
	Raw []Value
}
