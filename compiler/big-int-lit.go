package compiler

import "math/big"

type BigIntLit struct {
	Sp  Span
	Val *big.Int
	Raw string
}

func (e *BigIntLit) Span() Span { return e.Sp }

func (e *BigIntLit) exprNode() {}
