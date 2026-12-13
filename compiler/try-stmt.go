package compiler

type TryStmt struct {
	Sp      Span
	Block   *BlockStmt
	Handler *CatchClause
	Final   *BlockStmt
}

func (s *TryStmt) Span() Span { return s.Sp }

func (s *TryStmt) stmtNode() {}
