package compiler

// FuncDecl is the AST node for a func declaration.
type FuncDecl struct {
	// Sp is the source span of the node.
	Sp Span
	// Name is the identifier name.
	Name string
	// NameSpan is the source span of the name.
	NameSpan Span
	// Params lists the formal parameters in order.
	Params []FuncParam
	// Body is the code executed.
	Body *BlockStmt
	// Async reports whether the function is async.
	Async bool
	// Generator reports whether the function is a generator.
	Generator bool
	// Declare reports whether this is a TypeScript ambient declaration.
	Declare bool
	// Sloppy reports that the declaration stands in sloppy code, where a
	// plain function's binding may leave its block (Annex B).
	Sloppy bool

	// sym is one plus the declared symbol ID, or zero when unset.
	sym uint32
	// scopeID is one plus the function scope ID, or zero when unset.
	scopeID int32
	// annexSym is one plus the Annex B function-scope symbol ID, or zero.
	annexSym uint32
}

// Span returns the source span of the node.
func (s *FuncDecl) Span() Span { return s.Sp }

func (s *FuncDecl) stmtNode() {}
