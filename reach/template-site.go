package reach

// TemplateSite holds cooked and raw string values for a tagged template literal.
type TemplateSite struct {
	Cooked []*Value
	Raw    []Value
}
