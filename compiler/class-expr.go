package compiler

// ClassExpr is the AST node for a class expression.
type ClassExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Name is the identifier name.
	Name string
	// Super is the extends expression, or nil when there is none.
	Super Expr
	// Members lists the class members in source order.
	Members []ClassMember
	// TSErr is the first error oxc's semantic pass reports for the class
	// in TypeScript (classTSError), which the analyzer reports in turn.
	TSErr *CompileError

	// sym is one plus the declared symbol ID, or zero when unset.
	sym uint32
}

// Span returns the source span of the node.
func (e *ClassExpr) Span() Span { return e.Sp }

func (e *ClassExpr) exprNode() {}
