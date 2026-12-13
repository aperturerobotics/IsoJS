package date

// DateLocaleRequest bundles the kind, locale tags, and options for date locale resolution.
type DateLocaleRequest struct {
	// Kind says which toLocale method was called.
	Kind DateKind
	// Tags holds the locale tags, in order.
	Tags []string
	// Options holds the option values that were given.
	Options DateLocaleOptions
}
