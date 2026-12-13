package compiler

type VarDecl struct {
	Sp      Span
	Kind    VarKind
	Declare bool
	Decls   []VarDeclarator
}

func (s *VarDecl) Span() Span { return s.Sp }

func (s *VarDecl) stmtNode() {}
