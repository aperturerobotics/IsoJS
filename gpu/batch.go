package gpu

// Batch holds the decoded ops and binary payload of a posted GPU batch.
type Batch struct {
	Ops   []Arg
	Bytes []byte
}
