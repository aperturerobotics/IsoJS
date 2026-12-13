package gpu

// Batch holds the decoded ops and binary payload of a posted GPU batch.
type Batch struct {
	// Ops is the batch's ops, each a list that starts with the op's name.
	Ops []Arg
	// Bytes is the batch's binary payload, which ops refer to by offset and length.
	Bytes []byte
}
