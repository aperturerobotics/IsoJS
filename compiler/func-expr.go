package compiler

// FuncExpr is the AST node for a func expression.
type FuncExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Name is the identifier name.
	Name string
	// Params lists the formal parameters in order.
	Params []FuncParam
	// Body is the code executed.
	Body *BlockStmt
	// Async reports whether the function is async.
	Async bool
	// Generator reports whether the function is a generator.
	Generator bool
	// Method reports whether the function is an object or class method,
	// whose Name is its key and binds nothing inside it.
	Method bool
	// ParamsAt is where a method's parameter list opens, where oxc's
	// function for the method starts.
	ParamsAt uint32

	// sym is one plus the named function expression symbol ID, or zero.
	sym uint32
	// scopeID is one plus the function scope ID, or zero when unset.
	scopeID int32
	// thisSym is one plus the derived constructor this symbol ID, or zero.
	thisSym uint32
}

// Span returns the source span of the node.
func (e *FuncExpr) Span() Span { return e.Sp }

func (e *FuncExpr) exprNode() {}
