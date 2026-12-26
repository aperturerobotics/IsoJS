package compiler

// plainMemberTarget returns target as a member expression an assignment or
// update writes through, unless its object is super, which those compile
// through the super paths.
func plainMemberTarget(target Expr) (*MemberExpr, bool) {
	m, ok := unwrapParens(target).(*MemberExpr)
	if !ok {
		return nil, false
	}
	if _, isSuper := unwrapParens(m.Object).(*SuperExpr); isSuper {
		return nil, false
	}
	return m, true
}

// emitMemberBase evaluates member m's object and, for a computed member, its
// key, which OpWriteKey checks against the object and converts to a property
// key once, as psychoscript's assignment and update do: obj, or obj key. A
// private member's name is an operand of its instructions, and so is a this
// they read themselves, which leaves nothing on the stack.
// A nullish object fails here, naming the unconverted key, before anything
// on the right runs.
func (c *bytecodeCompiler) emitMemberBase(m *MemberExpr) *CompileError {
	// Evaluate the object, then the computed key.
	priv, privErr := c.privateMember(m)
	if privErr == nil && c.privateOnThis(m) {
		return nil
	}
	if err := c.compileExpr(m.Object); err != nil {
		return err
	}
	if priv || !m.Computed {
		return privErr
	}
	if err := c.compileExpr(m.Property); err != nil {
		return err
	}
	c.pos = m.Sp.Start
	c.emitMember(Op{Code: OpWriteKey}, m.Object, m.Property)
	return nil
}

// emitMemberRead duplicates the base emitMemberBase left and reads the member
// through it: obj [key] -> obj [key] value.
func (c *bytecodeCompiler) emitMemberRead(m *MemberExpr) {
	// A private read of the frame's own this needs no base.
	c.pos = m.Sp.Start
	if c.privateOnThis(m) {
		c.emitPrivate(PrivateGet, m, PrivateThis)
		return
	}
	if _, priv := m.Property.(*PrivateNameExpr); priv {
		c.emit(Op{Code: OpDup})
		c.emitPrivate(PrivateGet, m, 0)
		return
	}
	if m.Computed {
		c.emit(Op{Code: OpDup2})
		c.emitMember(Op{Code: OpGetElem}, m.Object, m.Property)
		return
	}
	c.emit(Op{Code: OpDup})
	c.emitMember(Op{Code: OpGetProp, A: uint32(c.atom(m.Property.(*IdentExpr).Name)), Flags: GetPropUpdate}, m.Object, nil)
}

// emitMemberWrite stores the top into the member through the base below it,
// leaving the stored value: obj [key] value -> value.
func (c *bytecodeCompiler) emitMemberWrite(m *MemberExpr) {
	// A private write to the frame's own this needs no base.
	c.pos = m.Sp.Start
	if c.privateOnThis(m) {
		c.emitPrivate(PrivateSet, m, PrivateThis)
		return
	}
	if _, priv := m.Property.(*PrivateNameExpr); priv {
		c.emitPrivate(PrivateSet, m, 0)
		return
	}
	if m.Computed {
		c.emitMember(Op{Code: OpSetElem}, m.Object, m.Property)
		return
	}
	c.emitMember(Op{Code: OpSetProp, A: uint32(c.atom(m.Property.(*IdentExpr).Name))}, m.Object, nil)
}

// emitMemberDropBase discards the base under the top: obj [key] value -> value.
func (c *bytecodeCompiler) emitMemberDropBase(m *MemberExpr) {
	if c.privateOnThis(m) {
		return
	}
	if _, priv := m.Property.(*PrivateNameExpr); m.Computed && !priv {
		c.emit(Op{Code: OpRot3})
		c.emit(Op{Code: OpPop})
		c.emit(Op{Code: OpPop})
		return
	}
	c.emit(Op{Code: OpSwap})
	c.emit(Op{Code: OpPop})
}

// compileMemberAssign compiles assignment a to member m, evaluating the
// object and key once, in source order before the right side: a plain
// assignment writes the right side, a logical one reads first and writes only
// when it does not short-circuit, and a compound one combines the read with
// the right side.
func (c *bytecodeCompiler) compileMemberAssign(a *AssignExpr, m *MemberExpr) *CompileError {
	// Evaluate the base; a plain assignment then writes the right side.
	saved := c.pos
	defer func() { c.pos = saved }()
	if err := c.emitMemberBase(m); err != nil {
		return err
	}
	if a.Op == "=" {
		if err := c.compileNamed(a.Right, targetName(a.Left)); err != nil {
			return err
		}
		c.emitMemberWrite(m)
		return nil
	}

	// A logical assignment keeps the current value when it short-circuits.
	c.emitMemberRead(m)
	var jump OpCode
	switch a.Op {
	case "&&=":
		jump = OpJumpIfFalseKeep
	case "||=":
		jump = OpJumpIfTrueKeep
	case "??=":
		jump = OpJumpIfNotNullishKeep
	}
	if jump != 0 {
		skip := c.emit(Op{Code: jump})
		if err := c.compileNamed(a.Right, targetName(a.Left)); err != nil {
			return err
		}
		c.emitMemberWrite(m)
		end := c.emit(Op{Code: OpJump})
		c.patch(skip)
		c.emitMemberDropBase(m)
		c.patch(end)
		return nil
	}

	// A compound assignment combines the current value with the right side.
	if err := c.compileExpr(a.Right); err != nil {
		return err
	}
	c.emit(Op{Code: binaryOpCode(a.Op[:len(a.Op)-1])})
	c.emitMemberWrite(m)
	return nil
}

// compileMemberUpdate compiles ++ or -- (step OpInc or OpDec) on member m,
// evaluating the object and key once. The postfix form converts the old value
// with OpToNumeric (dec selects its message) and yields it.
func (c *bytecodeCompiler) compileMemberUpdate(m *MemberExpr, step OpCode, dec uint32, prefix bool) *CompileError {
	// Read the member through its base; a prefix update writes the new value.
	saved := c.pos
	defer func() { c.pos = saved }()
	if err := c.emitMemberBase(m); err != nil {
		return err
	}
	c.emitMemberRead(m)
	if prefix {
		c.emit(Op{Code: step})
		c.emitMemberWrite(m)
		return nil
	}

	// A postfix update keeps the old numeric value in a local.
	old := c.newLocal()
	c.emit(Op{Code: OpToNumeric, A: dec})
	c.emit(Op{Code: OpDup})
	c.emit(Op{Code: OpSetLocal, A: old})

	// Write the new value, then yield the old one in its place.
	c.emit(Op{Code: step})
	c.emitMemberWrite(m)
	c.emit(Op{Code: OpPop})
	c.emit(Op{Code: OpGetLocal, A: old})
	return nil
}

// thisStoreTarget reports whether a plain assignment to member m stores with
// OpSetPropThis: a static member of the frame's own this, which reads this
// after the value and so needs no temporary.
func (c *bytecodeCompiler) thisStoreTarget(m *MemberExpr) bool {
	if _, isThis := unwrapParens(m.Object).(*ThisExpr); !isThis || m.Computed {
		return false
	}
	_, bound := c.thisBinding()
	return !bound
}

// superMemberTarget returns target as a member of super, which an assignment
// or update reads and writes with OpGetSuper and OpPutSuper.
func superMemberTarget(target Expr) (*MemberExpr, bool) {
	m, ok := unwrapParens(target).(*MemberExpr)
	if !ok {
		return nil, false
	}
	_, isSuper := unwrapParens(m.Object).(*SuperExpr)
	return m, isSuper
}

// emitSuperSave moves the [home, this, (key)] base emitSuperBase pushed into
// new locals, so a read and the write after it share one evaluation, as
// psychoscript's super_save does. It returns the locals in push order.
func (c *bytecodeCompiler) emitSuperSave(flags uint8) []uint32 {
	// The base is two values, or three with a computed key.
	n := 2
	if flags&SuperComputed != 0 {
		n = 3
	}
	locals := make([]uint32, n)
	for i := range locals {
		locals[i] = c.newLocal()
	}
	for i := n - 1; i >= 0; i-- {
		c.emit(Op{Code: OpSetLocal, A: locals[i]})
	}
	return locals
}

// emitSuperLoad pushes the base emitSuperSave stored.
func (c *bytecodeCompiler) emitSuperLoad(locals []uint32) {
	for _, l := range locals {
		c.emit(Op{Code: OpGetLocal, A: l})
	}
}

// emitSuperPut writes the top into super member key through the saved base,
// leaving the written value: v -> v.
func (c *bytecodeCompiler) emitSuperPut(m *MemberExpr, base []uint32, key uint32, flags uint8) {
	// Park the value, reload the base under it and write.
	v := c.newLocal()
	c.emit(Op{Code: OpSetLocal, A: v})
	c.emitSuperLoad(base)
	c.emit(Op{Code: OpGetLocal, A: v})
	c.pos = m.Sp.Start
	c.emit(Op{Code: OpPutSuper, A: key, Flags: flags})
}

// compileSuperAssign compiles assignment a to super member m, evaluating the
// base and key once, before the right side, as psychoscript's super_assign
// does.
func (c *bytecodeCompiler) compileSuperAssign(a *AssignExpr, m *MemberExpr) *CompileError {
	// A plain assignment writes the right side through the base.
	saved := c.pos
	defer func() { c.pos = saved }()
	key, flags, err := c.emitSuperBase(m)
	if err != nil {
		return err
	}
	if a.Op == "=" {
		if err := c.compileNamed(a.Right, targetName(a.Left)); err != nil {
			return err
		}
		c.pos = m.Sp.Start
		c.emit(Op{Code: OpPutSuper, A: key, Flags: flags})
		return nil
	}

	// Read the member through a saved copy of the base.
	base := c.emitSuperSave(flags)
	c.emitSuperLoad(base)
	c.pos = m.Sp.Start
	c.emit(Op{Code: OpGetSuper, A: key, Flags: flags})

	// A logical assignment keeps the current value when it short-circuits.
	var jump OpCode
	switch a.Op {
	case "&&=":
		jump = OpJumpIfFalseKeep
	case "||=":
		jump = OpJumpIfTrueKeep
	case "??=":
		jump = OpJumpIfNotNullishKeep
	}
	if jump != 0 {
		skip := c.emit(Op{Code: jump})
		if err := c.compileNamed(a.Right, targetName(a.Left)); err != nil {
			return err
		}
		c.emitSuperPut(m, base, key, flags)
		c.patch(skip)
		return nil
	}

	// A compound assignment combines the current value with the right side.
	if err := c.compileExpr(a.Right); err != nil {
		return err
	}
	c.pos = a.Sp.Start
	c.emit(Op{Code: binaryOpCode(a.Op[:len(a.Op)-1])})
	c.emitSuperPut(m, base, key, flags)
	return nil
}

// compileSuperUpdate compiles ++ or -- (step OpInc or OpDec) on super member
// m, evaluating the base and key once, as psychoscript's super_update does.
// The postfix form yields the old value OpToNumeric made (dec selects its
// message).
func (c *bytecodeCompiler) compileSuperUpdate(m *MemberExpr, step OpCode, dec uint32, prefix bool) *CompileError {
	// Evaluate the base and key once.
	saved := c.pos
	defer func() { c.pos = saved }()
	key, flags, err := c.emitSuperBase(m)
	if err != nil {
		return err
	}

	// Read through a saved copy of the base and convert the value.
	base := c.emitSuperSave(flags)
	c.emitSuperLoad(base)
	c.pos = m.Sp.Start
	c.emit(Op{Code: OpGetSuper, A: key, Flags: flags})
	c.emit(Op{Code: OpToNumeric, A: dec})

	// Step and write the new value; a postfix update then yields the old one.
	old := uint32(0)
	if !prefix {
		old = c.newLocal()
		c.emit(Op{Code: OpDup})
		c.emit(Op{Code: OpSetLocal, A: old})
	}
	c.emit(Op{Code: step})
	c.emitSuperPut(m, base, key, flags)
	if !prefix {
		c.emit(Op{Code: OpPop})
		c.emit(Op{Code: OpGetLocal, A: old})
	}
	return nil
}
