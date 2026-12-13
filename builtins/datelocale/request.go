package datelocale

// Request bundles the method kind, locale tags, and raw options for resolution.
type Request struct {
	Kind    DateKind
	Tags    []string
	Options Options
}
