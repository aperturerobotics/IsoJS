package builtins

// StringTable stores and interns strings for a VM instance.
type StringTable struct {
	entries []StrRef
	intern  map[string]StrID
}
