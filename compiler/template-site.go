package compiler

// TemplateSite holds the cooked and raw strings for a tagged template literal.
type TemplateSite struct {
	// Cooked holds the cooked text of each string part.
	Cooked []string
	// CookedValid reports per part whether the cooked text is defined; a part with an invalid escape cooks to undefined.
	CookedValid []bool
	// Raw holds the raw source text of each string part.
	Raw []string
}
