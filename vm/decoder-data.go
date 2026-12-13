package vm

// DecoderData holds the options of a TextDecoder and the state a streamed
// decode carries from one call to the next.
type DecoderData struct {
	// Encoding is the name of the text encoding.
	Encoding string
	// Fatal reports whether malformed input is an error rather than replaced.
	Fatal bool
	// IgnoreBOM reports whether a leading byte order mark is kept in the output.
	IgnoreBOM bool
	// Queued holds the bytes of an incomplete sequence a streamed call left
	// at its end, decoded before the next call's input.
	Queued []byte
	// Seen reports whether a streamed call produced text since the stream
	// began, so a later byte order mark is kept.
	Seen bool
}
