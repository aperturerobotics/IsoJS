package compiler

type BlockStmt struct {
	Sp   Span
	Body []Stmt
}

func (s *BlockStmt) Span() Span { return s.Sp }

func (s *BlockStmt) stmtNode() {}
