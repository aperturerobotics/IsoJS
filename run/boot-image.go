package run

// BootImage is the state boot modules leave, which each run starts from.
type BootImage struct {
	Digest      string
	Atoms       *Strings
	Protos      []*FuncProto
	GlobalNames []Atom
	Globals     []Value
}
