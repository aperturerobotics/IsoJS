package snapshot

// ProtoMeta holds immutable debug/source metadata shared across compiled prototypes.
type ProtoMeta struct {
	// Name is the function name.
	Name string
	// Pos holds the source positions of the instructions.
	Pos []uint32
	// Source is the source text of the function.
	Source string
}
