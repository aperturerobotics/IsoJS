package compiler

// callee.go names the callee of each call and new for error messages, ported
// from psychoscript's compiler (callee_name, name_callee).

// calleeName returns how an error names callee e, or "" when it has no name:
// an identifier, a call of a named callee as "f(...)", or a member access by
// identifier or string literal key as "o.k", with parentheses removed.
func calleeName(e Expr) string {
	switch n := unwrapParens(e).(type) {
	case *IdentExpr:
		return n.Name
	case *CallExpr:
		if inner := calleeName(n.Callee); inner != "" {
			return inner + "(...)"
		}
	case *ChainExpr:
		return calleeName(n.Expr)
	case *MemberExpr:
		obj := calleeName(n.Object)
		if obj == "" {
			return ""
		}
		switch k := n.Property.(type) {
		case *IdentExpr:
			if !n.Computed {
				return obj + "." + k.Name
			}
		case *StrLit:
			if n.Computed {
				return obj + "." + k.Val
			}
		}
	}
	return ""
}

// nameCallee records the name of callee for the call or new instruction just
// emitted, so the VM can name it when it is not callable or constructible.
// Instructions are emitted in order, so the records stay sorted by index.
func (c *bytecodeCompiler) nameCallee(callee Expr) {
	if callee == nil {
		return
	}
	if name := calleeName(callee); name != "" {
		at := uint32(len(c.cur().code) - 1)
		c.cur().callees = append(c.cur().callees, [2]uint32{at, uint32(c.atom(name))})
	}
}
