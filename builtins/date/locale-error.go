package date

// LocaleError represents an ECMAScript RangeError or TypeError raised during locale resolution.
type LocaleError struct {
	// Kind says whether the error is a RangeError or a TypeError.
	Kind LocaleErrorKind
	// Message is the error message.
	Message string
}

// Error returns the message, so that a LocaleError is an error.
func (e *LocaleError) Error() string { return e.Message }
