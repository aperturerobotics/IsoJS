package date

// LocaleArgs holds the converted locale tag strings and option entries from ReadLocaleArgs.
type LocaleArgs struct {
	// Tags holds the locale tags as text, in order.
	Tags []string
	// Options holds the option values that were given, converted to primitives.
	Options []OptionEntry
}
