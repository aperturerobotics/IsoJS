package date

// OptionEntry pairs an index in an option-name table with its converted primitive Value.
type OptionEntry struct {
	// Index is the position of the option in the name table.
	Index int
	// Value is the converted option value.
	Value Value
}
