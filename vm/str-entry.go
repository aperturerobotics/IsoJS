package vm

// StrEntry stores a string's text or a lazy cons-string rope of two StrIDs.
type StrEntry struct {
	Text    string
	Left    StrID
	Right   StrID
	ByteLen int
	IsRope  bool
	Builder bool
}
