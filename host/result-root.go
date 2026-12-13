package host

// ResultRoot is a host result whose functions its owner's snapshot hooks can
// bring back: the value as the host returned it, and the range [Start, End)
// of RunHost.Functions made from it.
type ResultRoot struct {
	// Owner names the module whose hooks restore the functions.
	Owner string
	// Value is the result as the host returned it.
	Value HostValue
	// Start is the first index of RunHost.Functions made from the result.
	Start int
	// End is the index just past the last of them.
	End int
}
