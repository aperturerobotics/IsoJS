package std

// Revealed holds outgoing bytes with all secret handles substituted, plus the secret values
// that were written so callers can redact them from values returned to a VM.
type Revealed struct {
	// Bytes is the data with every secret handle replaced by its value.
	Bytes []byte
	// Secrets lists the secret values that were written.
	Secrets [][]byte
}

// Zero clears all secret byte buffers held by Revealed.
func (r *Revealed) Zero() {
	clear(r.Bytes)
	for i := range r.Secrets {
		clear(r.Secrets[i])
	}
}
