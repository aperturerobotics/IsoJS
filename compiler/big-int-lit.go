package compiler

import "math/big"

// BigIntLit is the AST node for a big int literal.
type BigIntLit struct {
	// Sp is the source span of the node.
	Sp Span
	// Val is the parsed literal value.
	Val *big.Int
	// Raw is the literal's source text.
	Raw string
}

// Span returns the source span of the node.
func (e *BigIntLit) Span() Span { return e.Sp }

func (e *BigIntLit) exprNode() {}
