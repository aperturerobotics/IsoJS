package snapshot

// ProtoMeta holds immutable debug/source metadata shared across compiled prototypes.
type ProtoMeta struct {
	Name   string
	Pos    []uint32
	Source string
}
