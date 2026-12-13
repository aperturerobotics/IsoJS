package runtime

// Translate configures argument translation for host calls.
type Translate struct {
	Functions TranslateFunctions
	Promises  TranslatePromises
}
