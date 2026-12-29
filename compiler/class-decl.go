package compiler

// ClassDecl is the AST node for a class declaration.
type ClassDecl struct {
	// Sp is the source span of the node.
	Sp Span
	// Name is the identifier name.
	Name string
	// NameSpan is the source span of the name.
	NameSpan Span
	// Super is the extends expression, or nil when there is none.
	Super Expr
	// Members lists the class members in source order.
	Members []ClassMember
	// Declare reports whether this is a TypeScript ambient declaration.
	Declare bool
	// Abstract reports whether this is a TypeScript abstract declaration.
	Abstract bool
	// TSErr is the first error oxc's semantic pass reports for the class
	// in TypeScript (classTSError), which the analyzer reports in turn.
	TSErr *CompileError

	// sym is one plus the declared symbol ID, or zero when unset.
	sym uint32
	// hoisted reports that hoistLexical declared this class at block entry.
	hoisted bool
}

// Span returns the source span of the node.
func (s *ClassDecl) Span() Span { return s.Sp }

func (s *ClassDecl) stmtNode() {}
