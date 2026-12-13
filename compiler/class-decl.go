package compiler

type ClassDecl struct {
	Sp       Span
	Name     string
	NameSpan Span
	Super    Expr
	Members  []ClassMember
	Declare  bool
	Abstract bool
}

func (s *ClassDecl) Span() Span { return s.Sp }

func (s *ClassDecl) stmtNode() {}
