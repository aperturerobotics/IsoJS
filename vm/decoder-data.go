package vm

// DecoderData holds the options of a TextDecoder.
type DecoderData struct {
	Encoding  string
	Fatal     bool
	IgnoreBOM bool
}
