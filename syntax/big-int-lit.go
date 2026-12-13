package syntax

import "math/big"

// BigIntLit represents a BigInt literal (e.g. 42n).
type BigIntLit struct {
	Value *big.Int
	Raw   string
	Span  Span
}

func (n *BigIntLit) GetSpan() Span { return n.Span }

func (n *BigIntLit) exprNode() {}
