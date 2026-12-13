package locale

// FallbackLocale is a locale-independent provider: Dates in UTC ISO-8601,
// numbers as plain decimal strings, and strings compared by UTF-16 code units.
type FallbackLocale struct{}
