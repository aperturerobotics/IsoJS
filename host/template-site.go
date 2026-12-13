package host

// TemplateSite is a tagged template's text, as string constants: each part
// cooked (nil for an invalid escape) and raw.
type TemplateSite struct {
	Cooked []*Value
	Raw    []Value
}
