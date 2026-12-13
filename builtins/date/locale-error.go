package date

// LocaleError represents an ECMAScript RangeError or TypeError raised during locale resolution.
type LocaleError struct {
	Kind    LocaleErrorKind
	Message string
}

func (e *LocaleError) Error() string { return e.Message }
