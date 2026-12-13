package core

// ProgramLineRange maps errors outside [First, Last] (1-based, inclusive) to the nearest program line.
type ProgramLineRange struct {
	// First is the first program line.
	First uint32
	// Last is the last program line.
	Last uint32
}
