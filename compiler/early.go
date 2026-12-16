package compiler

import "strings"

// early.go applies the early errors that depend on where a construct stands,
// after parsing, as oxc's semantic checker does for psychoscript: super and
// new.target outside the functions that allow them, arguments in a class
// field or static block, a label nested in its own name, class members a
// class may not have, accessors with the wrong parameter count, and a
// repeated __proto__ in an object literal. The walk visits each node once
// and stops at the first error.

// awaitMode says what await is in the code being walked.
type awaitMode uint8

const (
	// awaitName is a plain identifier, as in a non-async function.
	awaitName awaitMode = iota
	// awaitTop is the operator of a top-level async program, where a
	// declaration may still bind the name, as psychoscript renames it.
	awaitTop
	// awaitAsync is the operator of an async function, binding nothing.
	awaitAsync
)

// earlyCtx is what the code being walked may use.
type earlyCtx struct {
	// await is what await means here.
	await awaitMode
	// gen marks a generator body, where yield is the operator.
	gen bool
	// params marks a function's parameters, which may not contain an
	// await or yield expression.
	params bool
	// superCall allows super(): a derived class's constructor.
	superCall bool
	// superProp allows super.x: a method, field or static block.
	superProp bool
	// newTarget allows new.target: any non-arrow function or class element.
	newTarget bool
	// noArguments names where arguments is forbidden: "class field
	// initializer" or "static initialization block"; empty allows it.
	noArguments string
	// method marks code whose innermost enclosing non-arrow function is a
	// method, where a misplaced super() is outside a subclass constructor
	// rather than outside a method.
	method bool
	// labels are the enclosing labels within the current function.
	labels []string
	// topParams marks the parameters of a non-async arrow at the top
	// level, where psychoscript renames an escaped await to a name.
	topParams bool
}

// earlyChecker walks a program for its early errors.
type earlyChecker struct {
	err *CompileError
	// topAwait is one past the offset of the first await the top level
	// binds where await is the operator, or 0. psychoscript parses such a
	// program again with the binding renamed, and when that parse fails it
	// reports the first module error, which is this binding.
	topAwait uint32
	// src is the program's source, which places errors at tokens the AST
	// does not keep.
	src string
}

// checkEarly returns the first early error in prog, or nil. The top level
// of a program, unless it is a synchronous module, is async.
func checkEarly(prog *ProgramAST, src string, syncModule bool) *CompileError {
	// Walk the body from the top level's await context.
	c := &earlyChecker{src: src}
	top := earlyCtx{await: awaitTop}
	if syncModule {
		top.await = awaitName
	}
	c.stmts(prog.Body, top)
	return c.err
}

// fail records the first error.
func (c *earlyChecker) fail(msg string, at uint32) {
	if c.err == nil {
		c.err = parseErrorAt(msg, at)
	}
}

// failAwait records an error about await read where it is the operator, which
// is reported at an earlier top-level await binding when there is one.
func (c *earlyChecker) failAwait(msg string, at uint32) {
	if c.topAwait != 0 && c.topAwait-1 < at {
		msg, at = awaitBindingMessage, c.topAwait-1
	}
	c.fail(msg, at)
}

// awaitBindingFirst returns err, or the await binding error when the top
// level bound await, where it is the operator, before err's offset:
// psychoscript renames such bindings and parses again, and when that fails it
// reports the first module error, which is the binding.
func (p *parser) awaitBindingFirst(err *CompileError) *CompileError {
	// A lexical error oxc recovers from comes before every parser error,
	// even where the lookahead met it past the parser's failure.
	if p.lex.recovered != nil {
		return p.lex.recovered
	}

	// An escaped await read in an operand position is a module error too.
	if at := p.escAwait.refAt; at != 0 && (err.Offset == nil || *err.Offset > at-1) && (p.topAwait == 0 || at < p.topAwait) {
		return parseErrorAt(escapedKeywordMessage, at-1)
	}
	if p.topAwait == 0 || err.Offset == nil || *err.Offset <= p.topAwait-1 {
		return err
	}
	return parseErrorAt(awaitBindingMessage, p.topAwait-1)
}

// plainWord reports whether src spells word at at without escapes. The top
// level reads an escaped await as a name: psychoscript renames it, with
// the plain ones that bind, before its module parse.
func plainWord(src string, at uint32, word string) bool {
	return strings.HasPrefix(src[min(int(at), len(src)):], word)
}

// awaitBindingMessage is the error for binding await where it is the operator.
const awaitBindingMessage = "Cannot use 'await' as identifier inside an async function"

// failUnexpected records an unexpected token at the first token at or after
// at, named as unexpectedToken names it.
func (c *earlyChecker) failUnexpected(at uint32) {
	at = nextTokenStart(c.src, at)
	c.fail(unexpectedToken(c.src, at), at)
}

// after returns the offset of the first b at or after at, or at.
func (c *earlyChecker) after(at uint32, b byte) uint32 {
	if int(at) <= len(c.src) {
		if i := strings.IndexByte(c.src[at:], b); i >= 0 {
			return at + uint32(i)
		}
	}
	return at
}

// awaitRef fails at a reference to await where await is the operator, as
// acorn reads it and fails at the token it cannot take as an operand. An
// escaped await is a name there, except as a shorthand property.
func (c *earlyChecker) awaitRef(e *IdentExpr, ctx earlyCtx) {
	if e.Name == "await" && ctx.await != awaitName {
		at := nextTokenStart(c.src, e.Sp.End)
		c.failAwait(unexpectedToken(c.src, at), at)
	}
}

// fnCtx is the context inside a non-arrow function: new.target and
// arguments are allowed, super only as a method allows it, await and yield
// as its kind makes them, and no label crosses in.
func fnCtx(superProp, superCall, async, gen bool) earlyCtx {
	ctx := earlyCtx{newTarget: true, superProp: superProp, superCall: superCall, gen: gen, method: superProp}
	if async {
		ctx.await = awaitAsync
	}
	return ctx
}

// binding fails when name may not be bound in ctx: await in an async
// function, yield in a generator.
func (c *earlyChecker) binding(name string, at uint32, ctx earlyCtx) {
	if name == "await" && ctx.await == awaitAsync && (!ctx.topParams || plainWord(c.src, at, name)) {
		c.failAwait(awaitBindingMessage, at)
	}
	if name == "await" && ctx.await == awaitTop && c.topAwait == 0 {
		c.topAwait = at + 1
	}
	if name == "yield" && ctx.gen {
		c.fail("Cannot use 'yield' as identifier inside a generator", at)
	}
}

// stmts checks each statement of list.
func (c *earlyChecker) stmts(list []Stmt, ctx earlyCtx) {
	for _, s := range list {
		c.stmt(s, ctx)
	}
}

// stmt checks one statement and the statements and expressions inside it.
func (c *earlyChecker) stmt(st Stmt, ctx earlyCtx) {
	if st == nil || c.err != nil {
		return
	}
	switch s := st.(type) {
	case *BlockStmt:
		c.stmts(s.Body, ctx)
	case *ExprStmt:
		c.expr(s.Expr, ctx)
	case *VarDecl:
		c.varDecl(s, ctx)
	case *FuncDecl:
		c.binding(s.Name, s.NameSpan.Start, ctx)
		c.function(s.Params, s.Body, fnCtx(false, false, s.Async, s.Generator))
	case *ClassDecl:
		c.binding(s.Name, s.NameSpan.Start, ctx)
		c.class(s.Super, s.Members, ctx)
	case *IfStmt:
		c.expr(s.Test, ctx)
		c.stmt(s.Cons, ctx)
		c.stmt(s.Alt, ctx)
	case *WhileStmt:
		c.expr(s.Test, ctx)
		c.stmt(s.Body, ctx)
	case *WithStmt:
		c.expr(s.Object, ctx)
		c.stmt(s.Body, ctx)
	case *DoWhileStmt:
		c.stmt(s.Body, ctx)
		c.expr(s.Test, ctx)
	case *ForStmt:
		if s.InitDecl != nil {
			c.varDecl(s.InitDecl, ctx)
		}
		c.expr(s.InitExpr, ctx)
		c.expr(s.Test, ctx)
		c.expr(s.Update, ctx)
		c.stmt(s.Body, ctx)
	case *ForInOfStmt:
		if s.LeftDecl != nil {
			c.varDecl(s.LeftDecl, ctx)
		}
		c.target(s.LeftExpr, ctx)
		c.expr(s.Right, ctx)
		c.stmt(s.Body, ctx)
	case *ReturnStmt:
		c.expr(s.Arg, ctx)
	case *ThrowStmt:
		c.expr(s.Arg, ctx)
	case *LabeledStmt:
		c.labeled(s, ctx)
	case *SwitchStmt:
		c.expr(s.Disc, ctx)
		for _, cs := range s.Cases {
			c.expr(cs.Test, ctx)
			c.stmts(cs.Cons, ctx)
		}
	case *TryStmt:
		c.stmt(s.Block, ctx)
		if s.Handler != nil {
			c.pattern(s.Handler.Param, ctx)
			c.stmt(s.Handler.Body, ctx)
		}
		if s.Final != nil {
			c.stmt(s.Final, ctx)
		}
	}
}

// labeled fails when a label repeats an enclosing one in the same function,
// or names await where await is reserved.
func (c *earlyChecker) labeled(s *LabeledStmt, ctx earlyCtx) {
	// Refuse an await or yield label where it is an operator, at the colon
	// the operator cannot take, and a repeated label.
	if s.Label == "await" && ctx.await != awaitName && plainWord(c.src, s.Sp.Start, "await") {
		at := nextTokenStart(c.src, s.Sp.Start+5)
		c.failAwait(unexpectedToken(c.src, at), at)
	}
	if s.Label == "yield" && ctx.gen {
		c.failUnexpected(s.Sp.Start + uint32(len(s.Label)))
	}
	for _, l := range ctx.labels {
		if l == s.Label {
			c.fail("Label '"+s.Label+"' is already declared", s.Sp.Start)
			return
		}
	}

	// Check the body with this label added to a copy of the enclosing ones.
	inner := ctx
	inner.labels = append(append([]string(nil), ctx.labels...), s.Label)
	c.stmt(s.Body, inner)
}

// varDecl checks a declaration's bindings and initializers.
func (c *earlyChecker) varDecl(d *VarDecl, ctx earlyCtx) {
	for _, dc := range d.Decls {
		c.pattern(dc.ID, ctx)
		c.expr(dc.Init, ctx)
	}
}

// pattern walks a binding pattern's computed keys and defaults.
func (c *earlyChecker) pattern(pat Pattern, ctx earlyCtx) {
	switch pt := pat.(type) {
	case *IdentPattern:
		c.binding(pt.Name, pt.Sp.Start, ctx)
	case *ArrayPattern:
		for _, el := range pt.Elems {
			c.pattern(el.Pattern, ctx)
			c.expr(el.Default, ctx)
		}
	case *ObjectPattern:
		for _, pr := range pt.Props {
			if pr.Computed {
				c.expr(pr.Key, ctx)
			}
			c.pattern(pr.Value, ctx)
			c.expr(pr.Default, ctx)
		}
	}
}

// function walks a function's parameters and body in ctx, its own context.
func (c *earlyChecker) function(params []FuncParam, body *BlockStmt, ctx earlyCtx) {
	pctx := ctx
	pctx.params = true
	for _, prm := range params {
		c.pattern(prm.Pattern, pctx)
		c.expr(prm.Default, pctx)
	}
	if body != nil {
		c.stmts(body.Body, ctx)
	}
}

// accessor fails when a getter takes a parameter or a setter does not take
// exactly one plain one. A count error stands at the parameter list, the
// first ( after the key ending at keyEnd.
func (c *earlyChecker) accessor(getter bool, fn *FuncExpr, keyEnd uint32) {
	if fn == nil {
		return
	}
	if getter && len(fn.Params) != 0 {
		c.fail("getter should have no params", c.after(keyEnd, '('))
	}
	if !getter && len(fn.Params) != 1 {
		c.fail("setter should have exactly one param", c.after(keyEnd, '('))
	}
	if !getter && len(fn.Params) == 1 && fn.Params[0].Rest {
		c.fail("Setter cannot use rest params", fn.Params[0].Sp.Start)
	}
}

// keyEnd returns where a member's key ends: past the ] of a computed key.
func (c *earlyChecker) keyEnd(key Expr, computed bool, start uint32) uint32 {
	if key == nil {
		return start
	}
	if computed {
		return c.after(key.Span().End, ']')
	}
	return key.Span().End
}

// class walks a class: its heritage and computed keys in the outer context,
// its members in theirs, failing on members a class may not have.
func (c *earlyChecker) class(super Expr, members []ClassMember, ctx earlyCtx) {
	// Walk the heritage in the outer context.
	c.expr(super, ctx)
	derived := super != nil

	// Check each member's name, then walk it.
	ctorSeen := false
	for i := range members {
		m := &members[i]
		c.classMemberName(m, &ctorSeen)
		if m.Computed {
			c.expr(m.Key, ctx)
		}
		switch {
		case m.Method != nil:
			if m.Kind != ClassMethod {
				c.accessor(m.Kind == ClassGetter, m.Method, c.keyEnd(m.Key, m.Computed, m.Sp.Start))
			}
			isCtor := isClassCtor(m)
			c.function(m.Method.Params, m.Method.Body, fnCtx(true, isCtor && derived, m.Method.Async, m.Method.Generator))
		case m.StaticBody != nil:
			c.stmts(m.StaticBody.Body, earlyCtx{newTarget: true, superProp: true, noArguments: "static initialization block", method: ctx.method})
		case m.Kind == ClassField:
			c.expr(m.Value, earlyCtx{newTarget: true, superProp: true, noArguments: "class field initializer", method: ctx.method})
		}
	}
}

// isClassCtor reports whether m is the class constructor.
func isClassCtor(m *ClassMember) bool {
	return m.Kind == ClassMethod && !m.Static && !m.Computed && !m.Private && m.KeyName == "constructor"
}

// classMemberName fails on a second constructor, a special constructor, a
// static prototype or a field named constructor.
func (c *earlyChecker) classMemberName(m *ClassMember, ctorSeen *bool) {
	if m.Computed || m.Private || m.Kind == ClassStaticBlock {
		return
	}
	// Most errors stand at the key; acorn reads an identifier constructor
	// as a method and fails at the token after it.
	key := m.Sp.Start
	if m.Key != nil {
		key = m.Key.Span().Start
	}
	switch {
	case isClassCtor(m) && m.Method != nil && m.Method.Async:
		c.fail("Constructor can't be an async method", key)
	case isClassCtor(m) && m.Method != nil && m.Method.Generator:
		c.fail("Constructor can't be a generator", key)
	case isClassCtor(m):
		if *ctorSeen {
			c.fail("Duplicate constructor in the same class", m.Sp.Start)
		}
		*ctorSeen = true
	case m.KeyName == "constructor" && m.Kind == ClassField:
		if _, ident := m.Key.(*IdentExpr); ident && !m.Static {
			c.failUnexpected(m.Key.Span().End)
			return
		}
		c.fail("Classes can't have a field named 'constructor'", key)
	case m.KeyName == "constructor" && !m.Static:
		c.fail("Constructor can't have get/set modifier", key)
	case m.KeyName == "prototype" && m.Static:
		c.fail("Classes can't have a static field named 'prototype'", key)
	}
}

// target walks an assignment target, where an object literal is a pattern
// and may repeat __proto__.
func (c *earlyChecker) target(e Expr, ctx earlyCtx) {
	switch t := e.(type) {
	case *ObjectExpr:
		c.spreadComma(t.SpreadComma)
		for i := range t.Props {
			pr := &t.Props[i]
			if pr.Kind == ObjPropSpread && isLiteralPattern(pr.Value) {
				c.fail("Invalid rest element target in destructuring assignment", pr.Value.Span().Start)
			}
			if pr.Computed {
				c.expr(pr.Key, ctx)
			}
			c.target(pr.Value, ctx)
		}
	case *ArrayExpr:
		c.spreadComma(t.SpreadComma)
		for _, el := range t.Elems {
			c.target(el, ctx)
		}
	case *SpreadExpr:
		c.target(t.Arg, ctx)
	case *AssignExpr:
		if t.Op != "=" {
			c.expr(t, ctx)
			return
		}
		c.target(t.Left, ctx)
		c.expr(t.Right, ctx)
	default:
		c.expr(e, ctx)
	}
}

// spreadComma fails on a spread an assignment target's literal has before
// a comma: at the comma when the literal closes after it, else at the spread.
func (c *earlyChecker) spreadComma(sc *SpreadComma) {
	switch {
	case sc == nil:
	case sc.Trailing:
		c.fail("Comma is not permitted after the rest element", sc.Comma)
	default:
		c.fail("Spread must be last element", sc.Spread)
	}
}

// object fails on a repeated __proto__ property and walks the literal.
func (c *earlyChecker) object(o *ObjectExpr, ctx earlyCtx) {
	protoSeen := false
	for i := range o.Props {
		pr := &o.Props[i]
		if pr.Kind == ObjPropInit && !pr.Computed && !pr.Shorthand && pr.KeyName == "__proto__" {
			if protoSeen {
				c.fail("Redefinition of __proto__ property", pr.Sp.Start)
				return
			}
			protoSeen = true
		}
		if pr.Computed {
			c.expr(pr.Key, ctx)
		}
		if id, ok := pr.Value.(*IdentExpr); ok && pr.Shorthand {
			c.awaitRef(id, ctx)
		}
		if a, ok := pr.Value.(*AssignExpr); ok && pr.Shorthand {
			c.fail("Shorthand property assignments are valid only in destructuring patterns", c.after(a.Left.Span().End, '='))
			return
		}
		fn, isFn := pr.Value.(*FuncExpr)
		switch {
		case pr.Kind == ObjPropGet || pr.Kind == ObjPropSet:
			c.accessor(pr.Kind == ObjPropGet, fn, c.keyEnd(pr.Key, pr.Computed, pr.Sp.Start))
			if isFn {
				c.function(fn.Params, fn.Body, fnCtx(true, false, false, false))
			}
		case pr.Kind == ObjPropMethod && isFn:
			c.function(fn.Params, fn.Body, fnCtx(true, false, fn.Async, fn.Generator))
		default:
			c.expr(pr.Value, ctx)
		}
	}
}

// exprs checks each expression of list.
func (c *earlyChecker) exprs(list []Expr, ctx earlyCtx) {
	for _, e := range list {
		c.expr(e, ctx)
	}
}

// expr checks one expression and the expressions inside it.
func (c *earlyChecker) expr(expr Expr, ctx earlyCtx) {
	if expr == nil || c.err != nil {
		return
	}
	switch e := expr.(type) {
	case *IdentExpr:
		// Where await is the operator, acorn reads it as one and fails at
		// the token it cannot take as an operand.
		if plainWord(c.src, e.Sp.Start, "await") {
			c.awaitRef(e, ctx)
		}
		if e.Name == "yield" && ctx.gen && ctx.params {
			c.fail("yield expression not allowed in formal parameter", e.Sp.Start)
		}
		if e.Name == "yield" && ctx.gen {
			c.fail("Cannot use 'yield' as identifier inside a generator", e.Sp.Start)
		}
		if ctx.noArguments != "" && e.Name == "arguments" {
			c.fail("'arguments' is not allowed in "+ctx.noArguments, e.Sp.Start)
		}
	case *SuperExpr:
		c.fail("'super' keyword outside a method", e.Sp.Start)
	case *MetaPropExpr:
		if e.Meta == "new" && !ctx.newTarget {
			c.fail("'new.target' can only be used in functions and class static block", e.Sp.Start)
		}
	case *MemberExpr:
		if _, ok := e.Object.(*SuperExpr); ok {
			if !ctx.superProp {
				c.fail("'super' keyword outside a method", e.Sp.Start)
			}
		} else {
			c.expr(e.Object, ctx)
		}
		if e.Computed {
			c.expr(e.Property, ctx)
		}
	case *CallExpr:
		if _, ok := e.Callee.(*SuperExpr); ok {
			if !ctx.superCall && ctx.method {
				c.fail("super() call outside constructor of a subclass", e.Sp.Start)
			}
			if !ctx.superCall {
				c.fail("'super' keyword outside a method", e.Sp.Start)
			}
		} else {
			c.expr(e.Callee, ctx)
		}
		c.exprs(e.Args, ctx)
	case *NewExpr:
		c.expr(e.Callee, ctx)
		c.exprs(e.Args, ctx)
	case *FuncExpr:
		inner := fnCtx(e.Method, false, e.Async, e.Generator)
		if !e.Method {
			c.binding(e.Name, e.Sp.Start, inner)
		}
		c.function(e.Params, e.Body, inner)
	case *ArrowExpr:
		c.arrow(e, ctx)
	case *ClassExpr:
		c.binding(e.Name, e.Sp.Start, ctx)
		c.class(e.Super, e.Members, ctx)
	case *ObjectExpr:
		c.object(e, ctx)
	case *AssignExpr:
		if e.Op == "=" {
			c.target(e.Left, ctx)
		} else {
			c.expr(e.Left, ctx)
		}
		c.expr(e.Right, ctx)
	case *ArrayExpr:
		c.exprs(e.Elems, ctx)
	case *AwaitExpr:
		if ctx.params {
			c.fail("await expression not allowed in formal parameter", e.Sp.Start)
		}
		c.expr(e.Arg, ctx)
	case *YieldExpr:
		if ctx.params {
			c.fail("yield expression not allowed in formal parameter", e.Sp.Start)
		}
		c.expr(e.Arg, ctx)
	case *SpreadExpr:
		c.expr(e.Arg, ctx)
	case *UnaryExpr:
		c.expr(e.Arg, ctx)
	case *UpdateExpr:
		c.expr(e.Arg, ctx)
	case *ParenExpr:
		c.expr(e.Expr, ctx)
	case *ChainExpr:
		c.expr(e.Expr, ctx)
	case *BinaryExpr:
		c.expr(e.Left, ctx)
		c.expr(e.Right, ctx)
	case *LogicalExpr:
		c.expr(e.Left, ctx)
		c.expr(e.Right, ctx)
	case *CondExpr:
		c.expr(e.Test, ctx)
		c.expr(e.Cons, ctx)
		c.expr(e.Alt, ctx)
	case *SeqExpr:
		c.exprs(e.Exprs, ctx)
	case *TemplateExpr:
		c.exprs(e.Exprs, ctx)
	case *TaggedTemplateExpr:
		c.expr(e.Tag, ctx)
		c.exprs(e.Quasi.Exprs, ctx)
	case *ImportCallExpr:
		c.expr(e.Source, ctx)
		c.expr(e.Options, ctx)
	}
}

// arrow walks an arrow function, which keeps its context's super,
// new.target and arguments. Its parameters may bind neither await where
// await is an operator nor, for an async arrow, at all.
func (c *earlyChecker) arrow(e *ArrowExpr, ctx earlyCtx) {
	// Walk the parameters, where await binds nothing if it is an operator.
	pctx := ctx
	pctx.params = true
	if e.Async || ctx.await != awaitName {
		pctx.await = awaitAsync
	}
	pctx.topParams = !e.Async && (ctx.await == awaitTop || ctx.topParams)
	for _, prm := range e.Params {
		c.pattern(prm.Pattern, pctx)
		c.expr(prm.Default, pctx)
	}

	// Walk the body, async if the arrow is.
	inner := ctx
	inner.labels, inner.params, inner.topParams = nil, false, false
	if e.Async {
		inner.await = awaitAsync
	}
	if e.BodyStmt != nil {
		c.stmts(e.BodyStmt.Body, inner)
	}
	c.expr(e.BodyExpr, inner)
}
