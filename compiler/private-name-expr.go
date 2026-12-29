package compiler

// PrivateNameExpr is the AST node for a private name used as an expression:
// the key of o.#x or o?.#x, which parse as a computed member, or the left
// side of #x in o. The analyzer resolves it to its class's hidden binding
// (see private.go). One with no binding, which a TypeScript declare field
// declares or psychoscript's language has no use for, is refused.
type PrivateNameExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Name is the private name with its '#'.
	Name string
	// Use is where the private member expression the name keys starts, or
	// the name's own start for #x in o: where the compile error points.
	Use uint32

	// sym is one plus the resolved private symbol ID, or zero.
	sym uint32
}

// Span returns the source span of the node.
func (e *PrivateNameExpr) Span() Span { return e.Sp }

func (e *PrivateNameExpr) exprNode() {}
