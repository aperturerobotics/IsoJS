package vm

// FuncProto holds the compiled bytecode and metadata for a function.
type FuncProto struct {
	Name     Atom
	Code     []Op
	Params   uint32
	Locals   uint32
	Captures []Capture
	IsAsync  bool
	IsGen    bool
	IsArrow  bool
	IsCtor   bool
	NoExtra  bool
	Source   uint32
	ICSlots  []ICSlot
}
