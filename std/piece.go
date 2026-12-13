package std

// Piece is either plain text or a secret handle found inside outgoing data.
type Piece struct {
	IsSecret  bool
	Text      []byte
	Bytes     []byte
	Encodings []Encoding
}
