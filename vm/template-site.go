package vm

// TemplateSite holds the cooked and raw strings of a tagged template literal.
type TemplateSite struct {
	Cooked []string
	Raw    []string
}
