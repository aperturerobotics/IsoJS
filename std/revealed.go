package std

// Revealed holds outgoing bytes with all secret handles substituted, plus the secret values
// that were written so callers can redact them from values returned to a VM.
type Revealed struct {
	Bytes   []byte
	Secrets [][]byte
}

// Zero clears all secret byte buffers held by Revealed.
func (r *Revealed) Zero() {
	clear(r.Bytes)
	for i := range r.Secrets {
		clear(r.Secrets[i])
	}
}
