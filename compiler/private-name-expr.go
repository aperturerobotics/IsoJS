package compiler

// PrivateNameExpr is the AST node for a private name used as an expression:
// the key of o.#x or o?.#x, which parse as a computed member, or the left
// side of #x in o. psychoscript parses private names and refuses them at run
// time, so the node compiles to the same SyntaxError as a private member.
type PrivateNameExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Name is the private name with its '#'.
	Name string
}

// Span returns the source span of the node.
func (e *PrivateNameExpr) Span() Span { return e.Sp }

func (e *PrivateNameExpr) exprNode() {}
