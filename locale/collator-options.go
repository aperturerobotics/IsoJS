package locale

// CollatorOptions holds resolved Intl.Collator options for localeCompare.
type CollatorOptions struct {
	Usage             Usage
	Collation         *string
	Numeric           *bool
	CaseFirst         *CaseFirst
	Sensitivity       *Sensitivity
	IgnorePunctuation bool
}
