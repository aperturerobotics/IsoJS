package syntax

import "math/big"

// BigIntLit represents a BigInt literal (e.g. 42n).
type BigIntLit struct {
	// Value is the parsed integer value.
	Value *big.Int
	// Raw is the literal source text.
	Raw string
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *BigIntLit) GetSpan() Span { return n.Span }

func (n *BigIntLit) exprNode() {}
