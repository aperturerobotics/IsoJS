package locale

// CollatorOptions holds resolved Intl.Collator options for localeCompare.
type CollatorOptions struct {
	// Usage says whether the collator sorts or searches.
	Usage Usage
	// Collation is the collation variant, or nil for the locale default.
	Collation *string
	// Numeric enables numeric ordering of digit runs, or nil for the locale
	// default.
	Numeric *bool
	// CaseFirst says which letter case sorts first, or nil for the locale default.
	CaseFirst *CaseFirst
	// Sensitivity is the comparison strength, or nil for the locale default.
	Sensitivity *Sensitivity
	// IgnorePunctuation makes the comparison skip punctuation.
	IgnorePunctuation bool
}
