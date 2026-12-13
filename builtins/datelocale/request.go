package datelocale

// Request bundles the method kind, locale tags, and raw options for resolution.
type Request struct {
	// Kind says which toLocale method was called.
	Kind DateKind
	// Tags holds the requested locale tags, in order.
	Tags []string
	// Options holds the raw option values.
	Options Options
}
