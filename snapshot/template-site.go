package snapshot

// TemplateSite holds cooked and raw strings for a tagged template literal.
type TemplateSite struct {
	// Cooked are the cooked strings of the template literal.
	Cooked []string
	// Raw are the raw strings of the template literal.
	Raw []string
}
