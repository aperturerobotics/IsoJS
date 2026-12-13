package compiler

type ClassMember struct {
	Sp         Span
	Kind       ClassMemberKind
	Static     bool
	Computed   bool
	Private    bool
	Key        Expr
	KeyName    string
	Value      Expr
	Method     *FuncExpr
	StaticBody *BlockStmt
	Declare    bool
	Abstract   bool
}
