package compiler

type EmptyStmt struct {
	Sp Span
}

func (s *EmptyStmt) Span() Span { return s.Sp }

func (s *EmptyStmt) stmtNode() {}
