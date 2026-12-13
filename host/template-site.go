package host

// TemplateSite is a tagged template's text, as string constants: each part
// cooked (nil for an invalid escape) and raw.
type TemplateSite struct {
	// Cooked are the cooked strings; nil marks an invalid escape.
	Cooked []*Value
	// Raw are the raw strings.
	Raw []Value
}
