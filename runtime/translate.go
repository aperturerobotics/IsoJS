package runtime

// Translate configures argument translation for host calls.
type Translate struct {
	// Functions says how functions in host call arguments are handled.
	Functions TranslateFunctions
	// Promises says how promises in host call arguments are handled.
	Promises TranslatePromises
}
