package core

// ProgramLineRange maps errors outside [First, Last] (1-based, inclusive) to the nearest program line.
type ProgramLineRange struct {
	First uint32
	Last  uint32
}
