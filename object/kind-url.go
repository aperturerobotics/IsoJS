package object

// KindUrl is a URL object.
type KindUrl struct {
	// Data holds the URL state.
	Data *UrlData
}

func (*KindUrl) isKind() {}
