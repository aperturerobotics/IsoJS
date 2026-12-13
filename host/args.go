package host

// Args are a host call's arguments as they crossed.
type Args struct {
	Kind   ArgsKind
	Values []HostValue
	Bytes  []byte
}

// List returns the arguments as a list.
func (a Args) List() []HostValue { return a.Values }

// Len returns how many arguments there are.
func (a Args) Len() int { return len(a.Values) }
