package mobile

// ProgramLines specifies the 1-based inclusive line range [First, Last] of a program within its source.
type ProgramLines struct {
	// First is the first line of the program.
	First uint32
	// Last is the last line of the program.
	Last uint32
}
