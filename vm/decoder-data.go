package vm

// DecoderData holds the options of a TextDecoder.
type DecoderData struct {
	// Encoding is the name of the text encoding.
	Encoding string
	// Fatal reports whether malformed input is an error rather than replaced.
	Fatal bool
	// IgnoreBOM reports whether a leading byte order mark is kept in the output.
	IgnoreBOM bool
}
