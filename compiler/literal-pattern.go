package compiler

// bindLiteral binds pattern pat from literal init, as a declaration's
// initializer, without building the literal when bindLiteralArray or
// bindLiteralObject admits the pair. ok false emits nothing, and the caller
// compiles init and binds it.
func (c *bytecodeCompiler) bindLiteral(pat Pattern, init Expr, isInit bool) (bool, *CompileError) {
	if p, a, ok := c.literalPattern(pat, init); ok {
		return true, c.bindLiteralPattern(p, a, isInit)
	}
	if p, o, ok := c.literalObjectPattern(pat, init); ok {
		return true, c.bindLiteralObject(p, o, isInit)
	}
	return false, nil
}

// patternTargets reports whether every target is a hole (nil) or a plain
// name, no name repeating: the names bind in another order than the
// pattern's, which no repeated name may observe.
func (c *bytecodeCompiler) patternTargets(targets []Pattern) bool {
	seen := make(map[symID]bool, len(targets))
	for _, t := range targets {
		if t == nil {
			continue
		}
		id, ok := t.(*IdentPattern)
		if !ok {
			return false
		}
		sid, ok := nodeSymID(id)
		if !ok || seen[sid] {
			return false
		}
		seen[sid] = true
	}
	return true
}

// maxLiteralPattern bounds the elements of an array literal whose pattern
// binds straight from the stack: the fused form compiles the pattern twice,
// once per path, so its code grows with each element.
const maxLiteralPattern = 16

// plainArrayLiteral reports init as an array literal of at most
// maxLiteralPattern plain elements: no hole, which reads through
// Array.prototype when walked, and no spread.
func plainArrayLiteral(init Expr) (*ArrayExpr, bool) {
	a, ok := unwrapParens(init).(*ArrayExpr)
	if !ok || len(a.Elems) == 0 || len(a.Elems) > maxLiteralPattern {
		return nil, false
	}
	for _, el := range a.Elems {
		if el == nil {
			return nil, false
		}
		if _, spread := el.(*SpreadExpr); spread {
			return nil, false
		}
	}
	return a, true
}

// literalPattern reports the array pattern and array literal of a binding
// such as const [a, b] = [x, y] that bindLiteralArray may bind straight
// from the stack: each pattern element is a hole or a distinct plain name
// with no default, nothing is rest, and the literal is plain.
func (c *bytecodeCompiler) literalPattern(pat Pattern, init Expr) (*ArrayPattern, *ArrayExpr, bool) {
	// Take an array pattern of bounded size bound from a plain literal.
	p, ok := pat.(*ArrayPattern)
	if !ok || len(p.Elems) == 0 || len(p.Elems) > maxLiteralPattern {
		return nil, nil, false
	}
	a, ok := plainArrayLiteral(init)
	if !ok {
		return nil, nil, false
	}

	// Every pattern element is a hole or a distinct plain name.
	targets := make([]Pattern, len(p.Elems))
	for i, el := range p.Elems {
		if el.Rest || el.Default != nil {
			return nil, nil, false
		}
		targets[i] = el.Pattern
	}
	if !c.patternTargets(targets) {
		return nil, nil, false
	}
	return p, a, true
}

// bindLiteralPattern binds array pattern p from array literal a, as
// literalPattern admits them, through bindLiteralArray.
func (c *bytecodeCompiler) bindLiteralPattern(p *ArrayPattern, a *ArrayExpr, isInit bool) *CompileError {
	stores := make([]func() *CompileError, len(p.Elems))
	for i, el := range p.Elems {
		if el.Pattern == nil {
			continue
		}
		stores[i] = func() *CompileError {
			c.pos = el.Sp.Start
			return c.bindPattern(el.Pattern, isInit)
		}
	}
	return c.bindLiteralArray(a, p.Sp.Start, stores, nil, func() *CompileError {
		return c.bindPattern(p, isInit)
	})
}

// assignLiteral compiles assignment statement e, such as [a, b] = [b, a]
// or [x[i], x[j]] = [x[j], x[i]], without building its array literal when
// every target is a hole, a distinct plain name stored in a local, cell or
// upvalue that is neither const nor possibly uninitialized, or a plain
// member. A name store neither throws nor runs code, so with names alone the
// stores run last first, popping straight from the stack. A member store may
// run a setter or throw, so with any member the elements pop into
// temporaries first and every target then evaluates its object and key and
// stores in pattern order, as the iterator walk does: only the walk's steps
// are skipped, and on a fresh array they run no code. The statement drops
// the assignment's value, the array, so nothing reads it. ok false emits
// nothing.
func (c *bytecodeCompiler) assignLiteral(e *AssignExpr) (bool, *CompileError) {
	// Take a plain assignment of a bounded array target from a plain literal.
	left, ok := e.Left.(*ArrayExpr)
	if e.Op != "=" || !ok || len(left.Elems) == 0 || len(left.Elems) > maxLiteralPattern {
		return false, nil
	}
	a, ok := plainArrayLiteral(e.Right)
	if !ok {
		return false, nil
	}

	// Every target is a hole, a distinct silent name or a plain member.
	seen := make(map[symID]bool, len(left.Elems))
	members := false
	for _, el := range left.Elems {
		if el == nil {
			continue
		}
		switch t := unwrapParens(el).(type) {
		case *IdentExpr:
			if t.sym == 0 {
				return false, nil
			}
			sid, ok := symID(t.sym-1), true
			if !ok || seen[sid] {
				return false, nil
			}
			if st := c.resolveStore(sid); st.tdz || st.isCon {
				return false, nil
			}
			seen[sid] = true
		case *MemberExpr:
			if !literalMemberTarget(t) {
				return false, nil
			}
			members = true
		default:
			return false, nil
		}
	}

	// Report the target's early errors as the generic assignment does.
	if err := CheckAssignmentAt(e.Left, e.Sp.Start); err != nil {
		return true, err
	}
	slow := func() *CompileError {
		if err := c.assignTarget(e.Left); err != nil {
			return err
		}
		c.emit(Op{Code: OpPop})
		return nil
	}
	if members {
		return true, c.assignLiteralOrdered(left, a, slow)
	}

	// Names alone pop straight from the stack, last first.
	stores := make([]func() *CompileError, len(left.Elems))
	for i, el := range left.Elems {
		if el == nil {
			continue
		}
		id := unwrapParens(el).(*IdentExpr)
		sid := symID(id.sym - 1)
		stores[i] = func() *CompileError {
			c.pos = id.Sp.Start
			c.emitSetSym(sid, false)
			return nil
		}
	}
	return true, c.bindLiteralArray(a, left.Sp.Start, stores, nil, slow)
}

// literalMemberTarget reports whether m is a member target assignLiteral
// may store in pattern order: not on super, not optional and not private,
// whose generic forms report an error or throw.
func literalMemberTarget(m *MemberExpr) bool {
	if _, ok := plainMemberTarget(m); !ok || m.Optional {
		return false
	}
	_, priv := m.Property.(*PrivateNameExpr)
	return !priv
}

// assignLiteralOrdered compiles assignLiteral's form with a member target:
// each element pops into a temporary, last first, and each target then
// evaluates its object and key and stores its temporary in pattern order.
// That is the generic walk's order of evaluation and stores, less its steps.
func (c *bytecodeCompiler) assignLiteralOrdered(left, a *ArrayExpr, slow func() *CompileError) *CompileError {
	// Pop each element into a temporary, dropping those of holes.
	temps := make([]uint32, len(left.Elems))
	stores := make([]func() *CompileError, len(left.Elems))
	for i, el := range left.Elems {
		if el == nil {
			continue
		}
		temps[i] = c.newLocal()
		stores[i] = func() *CompileError {
			c.emit(Op{Code: OpSetLocal, A: temps[i]})
			return nil
		}
	}

	// Store each temporary into its target in pattern order.
	ordered := func() *CompileError {
		for i, el := range left.Elems {
			if el == nil {
				continue
			}
			if err := c.storeTemp(el, temps[i]); err != nil {
				return err
			}
		}
		return nil
	}
	return c.bindLiteralArray(a, left.Sp.Start, stores, ordered, slow)
}

// storeTemp stores local slot into target, a silent name or a plain member
// as assignLiteral admits, leaving the stack as it found it.
func (c *bytecodeCompiler) storeTemp(target Expr, slot uint32) *CompileError {
	switch t := unwrapParens(target).(type) {
	case *IdentExpr:
		c.pos = t.Sp.Start
		c.emit(Op{Code: OpGetLocal, A: slot})
		c.emitSetSym(symID(t.sym-1), false)
		return nil
	case *MemberExpr:
		c.pos = t.Sp.Start
		if c.thisStoreTarget(t) {
			c.emit(Op{Code: OpGetLocal, A: slot})
			id := t.Property.(*IdentExpr)
			c.emitMember(Op{Code: OpSetPropThis, A: uint32(c.atom(id.Name))}, t.Object, nil)
			c.emit(Op{Code: OpPop})
			return nil
		}
		if err := c.compileExpr(t.Object); err != nil {
			return err
		}
		if t.Computed {
			if err := c.compileExpr(t.Property); err != nil {
				return err
			}
			c.emit(Op{Code: OpGetLocal, A: slot})
			c.emitMember(Op{Code: OpSetElem}, t.Object, t.Property)
		} else {
			id := t.Property.(*IdentExpr)
			c.emit(Op{Code: OpGetLocal, A: slot})
			c.emitMember(Op{Code: OpSetProp, A: uint32(c.atom(id.Name))}, t.Object, nil)
		}
		c.emit(Op{Code: OpPop})
		return nil
	}
	return nil
}

// bindLiteralArray binds the elements of array literal a to stores, one
// per pattern element, each popping the top into its target, nil for a
// hole. It builds no array while the VM walks arrays itself
// (OpJumpIfUnwalked): a walk of a fresh hole-free array reads no property,
// calls nothing and spends no fuel, and closing it does nothing, so taking
// each element from the stack is the same binding. The elements past the
// pattern are dropped and the targets past the literal take undefined. The
// stores run last first; the callers admit only stores that run no code,
// which makes the order unobservable. Once the protocol is patched, the
// literal becomes an array that slow, the generic pattern code at at,
// walks. after, when not nil, runs once the stores are done on the fused
// path, so a caller whose stores fill temporaries can store those into
// targets that run code, in its own order.
//
// The fused form saves the array, the iterator record and its try region:
// two values per name instead of about eight instructions and an array.
func (c *bytecodeCompiler) bindLiteralArray(a *ArrayExpr, at uint32, stores []func() *CompileError, after, slow func() *CompileError) *CompileError {
	// Evaluate the elements in order, as compileArrayLit does.
	for _, el := range a.Elems {
		if err := c.compileExpr(el); err != nil {
			return err
		}
	}
	saved := c.pos
	defer func() { c.pos = saved }()

	// Fit the elements to the pattern, then store them last first.
	c.pos = at
	unwalked := c.emit(Op{Code: OpJumpIfUnwalked})
	n, m := len(a.Elems), len(stores)
	for i := m; i < n; i++ {
		c.emit(Op{Code: OpPop})
	}
	for i := n; i < m; i++ {
		c.emit(Op{Code: OpUndef})
	}
	for i := m - 1; i >= 0; i-- {
		if stores[i] == nil {
			c.pos = at
			c.emit(Op{Code: OpPop})
			continue
		}
		if err := stores[i](); err != nil {
			return err
		}
	}

	// Run the caller's ordered stores, then skip the generic walk.
	if after != nil {
		if err := after(); err != nil {
			return err
		}
	}
	c.pos = at
	done := c.emit(Op{Code: OpJump})

	// A patched protocol builds the array and walks it.
	c.patch(unwalked)
	c.pos = a.Sp.Start
	c.emit(Op{Code: OpNewArray, A: uint32(n)})
	c.pos = at
	if err := slow(); err != nil {
		return err
	}
	c.patch(done)
	return nil
}

// literalObjectPattern reports the object pattern and object literal of a
// binding such as const { x, y } = { x: a, y: b } that bindLiteralObject
// may bind straight from the stack: the literal is plain fields with
// distinct static keys and no __proto__, which would set its prototype, and
// each pattern property names one of those keys statically, binding a
// distinct plain name with no default and no rest.
func (c *bytecodeCompiler) literalObjectPattern(pat Pattern, init Expr) (*ObjectPattern, *ObjectExpr, bool) {
	// Take an object pattern bound from a bounded literal of plain fields.
	p, ok := pat.(*ObjectPattern)
	if !ok || len(p.Props) == 0 {
		return nil, nil, false
	}
	o, ok := unwrapParens(init).(*ObjectExpr)
	if !ok || len(o.Props) == 0 || len(o.Props) > maxLiteralPattern || !plainFields(o) {
		return nil, nil, false
	}

	// The literal's keys are distinct, and none is __proto__.
	for i, prop := range o.Props {
		if prop.KeyName == "__proto__" || fieldIndex(o.Props[:i], prop.KeyName) >= 0 {
			return nil, nil, false
		}
	}

	// Each pattern property reads a distinct literal key into a distinct name.
	targets := make([]Pattern, len(p.Props))
	for i, prop := range p.Props {
		if prop.Rest || prop.Computed || prop.Default != nil || prop.Value == nil {
			return nil, nil, false
		}
		if fieldIndex(o.Props, prop.KeyName) < 0 {
			return nil, nil, false
		}
		for _, prev := range p.Props[:i] {
			if prev.KeyName == prop.KeyName {
				return nil, nil, false
			}
		}
		targets[i] = prop.Value
	}
	if !c.patternTargets(targets) {
		return nil, nil, false
	}
	return p, o, true
}

// fieldIndex is the index of the field keyed name in props, or -1.
func fieldIndex(props []ObjProp, name string) int {
	for i, prop := range props {
		if prop.KeyName == name {
			return i
		}
	}
	return -1
}

// bindLiteralObject binds object pattern p from object literal o, as
// literalObjectPattern admits them, without building the object. Each
// pattern property reads an own data field of the fresh object, which runs
// no code, finds what the literal put there and spends no fuel, and
// RequireCoercible passes any object, so the read value is the literal's
// value for that key. The values push in source order, as compileFieldLit
// pushes them; each then pops into the name that reads its key, last field
// first, or is dropped when no property reads it. A local, cell or upvalue
// store runs no code, so the order is unobservable. It needs no runtime
// guard: no patched builtin takes part in an own data read.
//
// The fused form saves the object and its fields, the copy and the read per
// property: one store per name instead of four instructions and an object.
func (c *bytecodeCompiler) bindLiteralObject(p *ObjectPattern, o *ObjectExpr, isInit bool) *CompileError {
	// Push each value in source order, naming anonymous functions by key.
	for _, prop := range o.Props {
		c.lastHome = false
		if err := c.compilePropValue(prop); err != nil {
			return err
		}
	}
	saved := c.pos
	defer func() { c.pos = saved }()

	// Pop each value into the name reading its key, last field first.
	for i := len(o.Props) - 1; i >= 0; i-- {
		at := -1
		for j, prop := range p.Props {
			if prop.KeyName == o.Props[i].KeyName {
				at = j
				break
			}
		}
		if at < 0 {
			c.pos = p.Sp.Start
			c.emit(Op{Code: OpPop})
			continue
		}
		c.pos = p.Props[at].Sp.Start
		if err := c.bindPattern(p.Props[at].Value, isInit); err != nil {
			return err
		}
	}
	return nil
}

// unpackable reports whether bindUnpacked may bind array pattern p: it has
// at most maxLiteralPattern elements, each a hole or a plain name with no
// default, and no rest. Binding such a name is a local, cell or upvalue
// store, which runs no code, so nothing between two steps of the walk can
// observe or change the array.
func (c *bytecodeCompiler) unpackable(p *ArrayPattern) bool {
	// Take a bounded pattern of holes and plain names.
	if len(p.Elems) == 0 || len(p.Elems) > maxLiteralPattern {
		return false
	}
	for _, el := range p.Elems {
		if el.Rest || el.Default != nil {
			return false
		}
		if el.Pattern == nil {
			continue
		}
		if _, ok := el.Pattern.(*IdentPattern); !ok {
			return false
		}
	}
	return true
}

// bindUnpacked binds the value on the stack to array pattern p, as
// unpackable admits it, without an iterator record while the value is a
// plain array the VM walks: OpUnpackArray replaces the array with its
// first elements, last first, and each name pops its element in pattern
// order. Walking such an array reads its elements and calls nothing,
// spends no fuel and closes doing nothing, and a store runs no code, so
// reading every element before the first store reads the same values. Any
// other value, or a patched protocol, jumps to the generic walk.
//
// The fused form saves the record, its try region and the steps: one
// instruction plus one store per name instead of about nine instructions.
//
// loopHead marks the names of a lexical loop head, which each iteration
// sets up afresh. Each arm sets them up after OpUnpackArray, so it stays
// the first instruction: a for-of loop whose body starts with it steps a
// Map entry or an entries record straight into the names (stepEntries).
// Each sets up only the captured names' cells (initHeadSlots).
func (c *bytecodeCompiler) bindUnpacked(p *ArrayPattern, isInit, loopHead bool) *CompileError {
	// Unpack the array, then bind each element in pattern order.
	c.pos = p.Sp.Start
	slow := c.emit(Op{Code: OpUnpackArray, B: uint32(len(p.Elems))})
	if loopHead {
		c.initHeadSlots(p)
	}
	for _, el := range p.Elems {
		if el.Pattern == nil {
			c.pos = p.Sp.Start
			c.emit(Op{Code: OpPop})
			continue
		}
		c.pos = el.Sp.Start
		if err := c.bindPattern(el.Pattern, isInit); err != nil {
			return err
		}
	}
	c.pos = p.Sp.Start
	done := c.emit(Op{Code: OpJump})

	// Any other value walks through the iterator protocol.
	c.patch(slow)
	if loopHead {
		c.initHeadSlots(p)
	}
	if err := c.bindArrayPattern(p, isInit); err != nil {
		return err
	}
	c.patch(done)
	return nil
}

// initHeadSlots sets up the slots of pat's names in a lexical loop head,
// which each iteration binds afresh. A captured name gets its fresh cell.
// A local's dead zone marker is dead unless the pattern itself reads a
// name: only a default or a computed key could reach a local before its
// store, since getters, iterators and proxies the walk calls run in other
// functions, and every read in the body compiles after the store. So
// without such an expression a local is only allocated.
func (c *bytecodeCompiler) initHeadSlots(pat Pattern) {
	if patternEvaluates(pat) {
		c.initPatternSlots(pat)
		return
	}
	c.forPatternNames(pat, func(sid symID) {
		if c.allocSym(sid).kind != storeLocal {
			c.initLexicalSlot(sid)
		}
	})
}

// patternEvaluates reports whether pat holds a default or a computed key,
// the only expressions a binding pattern evaluates.
func patternEvaluates(pat Pattern) bool {
	switch p := pat.(type) {
	case *ArrayPattern:
		for _, el := range p.Elems {
			if el.Default != nil || (el.Pattern != nil && patternEvaluates(el.Pattern)) {
				return true
			}
		}
	case *ObjectPattern:
		for _, prop := range p.Props {
			if prop.Computed || prop.Default != nil || patternEvaluates(prop.Value) {
				return true
			}
		}
	}
	return false
}

// forPatternNames calls fn with each bound name's symbol in pat, in
// pattern order.
func (c *bytecodeCompiler) forPatternNames(pat Pattern, fn func(symID)) {
	switch p := pat.(type) {
	case *IdentPattern:
		if p.sym != 0 {
			sid := symID(p.sym - 1)
			fn(sid)
		}
	case *ArrayPattern:
		for _, el := range p.Elems {
			if el.Pattern != nil {
				c.forPatternNames(el.Pattern, fn)
			}
		}
	case *ObjectPattern:
		for _, prop := range p.Props {
			c.forPatternNames(prop.Value, fn)
		}
	}
}
