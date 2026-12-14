package strbuiltin

// wtf builds a string from UTF-16 code units, which may include lone surrogates.
func wtf(us ...uint16) string { return fromUnits(us) }
