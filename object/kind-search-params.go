package object

// KindSearchParams is a URLSearchParams object.
type KindSearchParams struct {
	// Data holds the parameter list and its URL.
	Data *SearchParamsData
}

func (*KindSearchParams) isKind() {}
