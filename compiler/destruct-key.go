package compiler

// destructKeyRef is a key an object pattern read, kept so a later rest can
// exclude it: a static name, or the local holding a computed key.
type destructKeyRef struct {
	// name is the static key name, when computed is false.
	name string
	// local is the local holding the computed key, when computed is true.
	local uint32
	// computed reports whether the key was computed.
	computed bool
}

// hasRestProp reports whether an object pattern's properties end in a rest.
func hasRestProp(props []ObjectPatternProp) bool {
	for _, p := range props {
		if p.Rest {
			return true
		}
	}
	return false
}

// destructKey reads a pattern property's key from the object on the stack,
// consuming it, as psychoscript's destruct_key does: a static name with
// OpDestructProp, a computed key made a key by OpToKey and read with
// OpDestructElem. With keep, a computed key is also stored in a local so an
// object rest can exclude it.
func (c *bytecodeCompiler) destructKey(key Expr, name string, computed, keep bool) (destructKeyRef, *CompileError) {
	// For a static key, emit the property destructure and return a name reference.
	if !computed {
		c.emit(Op{Code: OpDestructProp, A: uint32(c.atom(name))})
		return destructKeyRef{name: name}, nil
	}
	if err := c.compileExpr(key); err != nil {
		return destructKeyRef{}, err
	}
	c.emitAt(key.Span().Start, Op{Code: OpToKey})
	ref := destructKeyRef{computed: true}
	if keep {
		ref.local = c.newLocal()
		c.emit(Op{Code: OpDup})
		c.emit(Op{Code: OpSetLocal, A: ref.local})
	}
	c.emit(Op{Code: OpDestructElem})
	return ref, nil
}

// pushKeys pushes the keys an object rest excludes, in read order.
func (c *bytecodeCompiler) pushKeys(keys []destructKeyRef) {
	for _, k := range keys {
		if k.computed {
			c.emit(Op{Code: OpGetLocal, A: k.local})
		} else {
			c.emit(Op{Code: OpConst, A: c.addStrConst(k.name)})
		}
	}
}
