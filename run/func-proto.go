package run

// FuncProto is a compiled function body.
type FuncProto struct {
	Code          []Op
	Meta          ProtoMeta
	Name          Atom
	NParams       uint16
	Length        uint16
	NLocals       uint16
	SourceTag     uint32
	IsAsync       bool
	IsGenerator   bool
	IsArrow       bool
	IsProgram     bool
	IsModuleEntry bool
	Class         uint8
	Home          bool
	NeedsExtra    bool
	Implicit      bool
}
