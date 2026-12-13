package builtins

// CollatorOptions holds validated options for String.prototype.localeCompare.
type CollatorOptions struct {
	Usage             Usage
	Collation         *string
	Numeric           *bool
	CaseFirst         *CaseFirst
	Sensitivity       *Sensitivity
	IgnorePunctuation bool
}
