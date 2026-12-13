package bytecode

// ProtoMeta holds cold metadata for a compiled function prototype.
type ProtoMeta struct {
	Pos      []uint32
	Captures []Capture
	Callees  []CalleeInfo
	Sites    []MemberSite
	Text     *SourceRange
	ICLen    uint32
}
