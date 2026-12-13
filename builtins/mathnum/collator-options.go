package builtins

// CollatorOptions holds validated options for String.prototype.localeCompare.
type CollatorOptions struct {
	// Usage selects sorting or searching.
	Usage Usage
	// Collation is the collation variant, or nil when none was requested.
	Collation *string
	// Numeric enables numeric ordering of digit runs, or is nil when it was not
	// requested.
	Numeric *bool
	// CaseFirst selects which case sorts first, or is nil when it was not
	// requested.
	CaseFirst *CaseFirst
	// Sensitivity selects the level of difference that counts, or is nil when it
	// was not requested.
	Sensitivity *Sensitivity
	// IgnorePunctuation skips punctuation when comparing.
	IgnorePunctuation bool
}
