package host

// Held is a host call's outcome, and whether the program took it.
type Held struct {
	result HostResult
	taken  bool
}

// Result returns the outcome.
func (h *Held) Result() HostResult { return h.result }

// Taken reports whether the program took the value.
func (h *Held) Taken() bool { return h.taken }
