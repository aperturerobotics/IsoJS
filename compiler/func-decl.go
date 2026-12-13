package compiler

type FuncDecl struct {
	Sp        Span
	Name      string
	NameSpan  Span
	Params    []FuncParam
	Body      *BlockStmt
	Async     bool
	Generator bool
	Declare   bool
}

func (s *FuncDecl) Span() Span { return s.Sp }

func (s *FuncDecl) stmtNode() {}
