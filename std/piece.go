package std

// Piece is either plain text or a secret handle found inside outgoing data.
type Piece struct {
	// IsSecret is true for a secret value and false for plain text.
	IsSecret bool
	// Text is the plain text of a piece that is not a secret.
	Text []byte
	// Bytes is the value of a secret piece.
	Bytes []byte
	// Encodings lists the encodings to apply to the secret value before it is
	// written.
	Encodings []Encoding
}
