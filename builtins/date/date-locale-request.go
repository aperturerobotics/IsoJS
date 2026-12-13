package date

// DateLocaleRequest bundles the kind, locale tags, and options for date locale resolution.
type DateLocaleRequest struct {
	Kind    DateKind
	Tags    []string
	Options DateLocaleOptions
}
