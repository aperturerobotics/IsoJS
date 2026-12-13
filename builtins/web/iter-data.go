package web

// IterData tracks state for a live iterator over URLSearchParams or Headers.
type IterData struct {
	Target ObjID
	Pos    int
	Kind   IterKind
}
