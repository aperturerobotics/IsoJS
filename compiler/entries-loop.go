package compiler

// entriesLoopCall returns the call x.entries(a) that for-of loop s
// iterates when the loop's head unpacks plain names (unpackable), so the
// loop may step the entries without the pairs (OpJumpIfEntries), and nil
// otherwise. The call must be a plain method call with one argument and
// no spread; whether its method is Object.entries is the VM's check, so
// any receiver qualifies here.
func (c *bytecodeCompiler) entriesLoopCall(s *ForInOfStmt) *CallExpr {
	// The head is a lexical declaration that unpacks plain names.
	if !s.IsOf || s.IsAwait || s.LeftDecl == nil || s.LeftDecl.Kind == VarKindVar || len(s.LeftDecl.Decls) == 0 {
		return nil
	}
	if ap, ok := s.LeftDecl.Decls[0].ID.(*ArrayPattern); !ok || !c.unpackable(ap) {
		return nil
	}

	// The right side is x.entries(a).
	call, ok := unwrapParens(s.Right).(*CallExpr)
	if !ok || call.Optional || len(call.Args) != 1 {
		return nil
	}
	if _, spread := call.Args[0].(*SpreadExpr); spread {
		return nil
	}
	m, ok := unwrapParens(call.Callee).(*MemberExpr)
	if !ok || m.Optional || m.Computed {
		return nil
	}
	if _, isSuper := unwrapParens(m.Object).(*SuperExpr); isSuper {
		return nil
	}
	if id, ok := m.Property.(*IdentExpr); !ok || id.Name != "entries" {
		return nil
	}
	return call
}

// compileEntriesCall emits call as compileCall emits a method call, with an
// OpJumpIfEntries between the argument and the OpCall, and returns that
// op's index for compileForInOf to give its slot and target. The guard
// sees the method, its receiver and the argument the call would take.
func (c *bytecodeCompiler) compileEntriesCall(call *CallExpr) (int, *CompileError) {
	// Evaluate the receiver and read the method, at the call's position.
	saved := c.pos
	defer func() { c.pos = saved }()
	c.pos = call.Span().Start
	m := unwrapParens(call.Callee).(*MemberExpr)
	if err := c.compileExpr(m.Object); err != nil {
		return 0, err
	}
	id := m.Property.(*IdentExpr)
	c.emitMember(Op{Code: OpGetMethod, A: uint32(c.atom(id.Name))}, m.Object, nil)

	// Push the argument, then the guard and the call it may skip.
	if err := c.compileExpr(call.Args[0]); err != nil {
		return 0, err
	}
	guard := c.emit(Op{Code: OpJumpIfEntries})
	c.calleeSite(call.Callee, c.emit(Op{Code: OpCall, A: 1}))
	c.nameCallee(call.Callee)
	return guard, nil
}
