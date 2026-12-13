package host

// TextSpan is a byte range [Start, End) of program source.
type TextSpan struct {
	Start uint32
	End   uint32
}
