package host

// ResultRoot is a host result whose functions its owner's snapshot hooks can
// bring back: the value as the host returned it, and the range [Start, End)
// of RunHost.Functions made from it.
type ResultRoot struct {
	Owner      string
	Value      HostValue
	Start, End int
}
