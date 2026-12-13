package hostfunc

// Failure represents a structured diagnostic failure with a kind, message, and suggestions.
type Failure struct {
	// Kind names the category of the failure.
	Kind string
	// Message describes the failure.
	Message HostString
	// Suggestions lists suggested fixes.
	Suggestions []HostString
}

// NewFailure creates a Failure with the given diagnostic kind and message.
func NewFailure(kind, message string) *Failure {
	return &Failure{
		Kind:    kind,
		Message: NewHostString(message),
	}
}

// WithKind overrides the failure diagnostic kind.
func (f *Failure) WithKind(kind string) *Failure {
	f.Kind = kind
	return f
}

// WithSuggestions sets the failure suggestions list.
func (f *Failure) WithSuggestions(suggestions ...string) *Failure {
	// Convert each suggestion string into a HostString.
	out := make([]HostString, len(suggestions))
	for i, s := range suggestions {
		out[i] = NewHostString(s)
	}
	f.Suggestions = out
	return f
}

// Error implements the error interface.
func (f *Failure) Error() string {
	return f.Message.ToStringLossy()
}
