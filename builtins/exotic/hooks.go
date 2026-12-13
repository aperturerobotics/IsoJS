package exotic

// Hooks groups the subsystem delegates invoked by exotic object operations.
type Hooks struct {
	// RegExp supplies RegExp property and inspection behavior.
	RegExp RegExpHooks
	// Bytes supplies byte-buffer, typed-array, and TextDecoder behavior.
	Bytes BytesHooks
	// Web supplies URL, URLSearchParams, and Headers behavior.
	Web WebHooks
	// Date supplies Date formatting, and may be nil to use the default formatter.
	Date DateHooks
}
