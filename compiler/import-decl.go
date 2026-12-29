package compiler

// ImportDecl is the AST node for an import declaration. At the top level
// of the program its bindings load before the body runs; a nested one
// declares its bindings, which stay undefined, and inside a function
// throws a SyntaxError when it runs, as in psychoscript.
type ImportDecl struct {
	// Sp is the source span of the node.
	Sp Span
	// Source is the module specifier.
	Source string
	// Specs lists the imported bindings in source order; none for a bare
	// import or an empty brace list.
	Specs []ImportSpec
	// Phase marks an import defer or import source declaration, which
	// psychoscript parses and refuses to compile.
	Phase bool

	// hoisted reports that hoistLexical declared this statement at block entry.
	hoisted bool
}

// Span returns the source span of the node.
func (s *ImportDecl) Span() Span { return s.Sp }

func (s *ImportDecl) stmtNode() {}
