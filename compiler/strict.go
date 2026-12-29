package compiler

// strict.go applies strict mode's early errors in the parser, as
// psychoscript's oxc parser does. Code is strict inside a class or after a
// "use strict" directive opening the program or a function body; the parser
// tracks it in p.strict while it reads that code. Parameters and a function
// name precede the directive that may make their function strict, so they
// are checked once the body is read.

// isStrictReserved reports whether name is a word strict code may not use as
// an identifier.
func isStrictReserved(name string) bool {
	if len(name) < 3 || len(name) > 10 {
		return false
	}
	switch name {
	case "implements", "interface", "let", "package", "private",
		"protected", "public", "static", "yield":
		return true
	}
	return false
}

// checkIdentRef fails when strict code names a reserved word at at.
func (p *parser) checkIdentRef(name string, at uint32) {
	if name == "enum" {
		p.fail(reservedWord(name), at)
		return
	}
	if p.strict && isStrictReserved(name) {
		p.fail(reservedWord(name), at)
	}
}

// checkBinding fails when name may not be bound in code of the given
// strictness: strict code binds no reserved word, eval or arguments.
func (p *parser) checkBinding(name string, at uint32, strict bool) {
	// Note the first await the top level binds where await is the operator.
	if name == "await" && p.inFunc == 0 && !p.syncModule && p.topAwait == 0 {
		p.topAwait = at + 1
	}

	// Refuse yield where it is the operator, and the reserved words.
	if name == "yield" && p.yield {
		p.recoverAt(parseErrorAt("Cannot use 'yield' as identifier inside a generator", at))
	}
	if name == "enum" {
		p.fail(reservedWord(name), at)
		return
	}
	if !strict {
		return
	}
	if isStrictReserved(name) {
		p.fail(reservedWord(name), at)
		return
	}

	// oxc's semantic pass refuses eval and arguments as it leaves the name.
	if name == "eval" || name == "arguments" {
		p.failSemanticLeave("Binding "+name+" in strict mode", at, at+uint32(len(name)))
	}
}

// reservedWord is the failure for a strict mode reserved word, as acorn
// words it.
func reservedWord(name string) string {
	return "The keyword '" + name + "' is reserved"
}

// checkAssignTarget fails when strict code assigns eval or arguments,
// directly or inside a destructuring target.
func (p *parser) checkAssignTarget(target Expr) {
	if !p.strict {
		return
	}
	switch t := target.(type) {
	case *IdentExpr:
		if t.Name == "eval" || t.Name == "arguments" {
			p.fail("Assigning to "+t.Name+" in strict mode", t.Sp.Start)
			return
		}
		p.checkBinding(t.Name, t.Sp.Start, true)
	case *ParenExpr:
		p.checkAssignTarget(t.Expr)
	case *AssignExpr:
		p.checkAssignTarget(t.Left)
	case *SpreadExpr:
		p.checkAssignTarget(t.Arg)
	case *ArrayExpr:
		for _, el := range t.Elems {
			if el != nil {
				p.checkAssignTarget(el)
			}
		}
	case *ObjectExpr:
		for i := range t.Props {
			if t.Props[i].Value != nil {
				p.checkAssignTarget(t.Props[i].Value)
			}
		}
	}
}

// patternBindings appends the identifiers pattern pat binds to out.
func patternBindings(pat Pattern, out []*IdentPattern) []*IdentPattern {
	switch pt := pat.(type) {
	case *IdentPattern:
		out = append(out, pt)
	case *ArrayPattern:
		for _, el := range pt.Elems {
			if el.Pattern != nil {
				out = patternBindings(el.Pattern, out)
			}
		}
	case *ObjectPattern:
		for _, prop := range pt.Props {
			out = patternBindings(prop.Value, out)
		}
	}
	return out
}

// simpleParams reports whether params are plain names, with no default,
// pattern or rest.
func simpleParams(params []FuncParam) bool {
	for _, prm := range params {
		if _, ok := prm.Pattern.(*IdentPattern); !ok || prm.Default != nil || prm.Rest {
			return false
		}
	}
	return true
}

// checkParams applies a parameter list's early errors once its function's
// mode is known. A "use strict" directive needs simple parameters. A name
// may repeat only in a sloppy function's simple list, never an arrow's or a
// method's (unique). Strict code binds no reserved word, eval or arguments.
// oxc's semantic pass reports the directive, which ends at strictEnd or is
// absent at 0, as it leaves it and the repeat as it binds it, so a later
// parse error comes first.
func (p *parser) checkParams(params []FuncParam, strict bool, strictEnd uint32, unique bool, at uint32) {
	// The directive needs a simple list.
	simple := simpleParams(params)
	if strictEnd != 0 && !simple {
		p.failSemanticLeave("Illegal 'use strict' directive in function with non-simple parameter list", at, strictEnd)
	}

	// Check each bound name and its repeats using stack storage for typical lists.
	var nameBuf [8]*IdentPattern
	names := nameBuf[:0]
	for _, prm := range params {
		names = patternBindings(prm.Pattern, names)
	}
	checkDup := strict || unique || !simple
	if len(names) <= len(nameBuf) {
		for i, id := range names {
			p.checkBinding(id.Name, id.Sp.Start, strict)
			if checkDup {
				for j := range i {
					if names[j].Name == id.Name {
						p.failSemantic("Argument name clash", id.Sp.Start)
						break
					}
				}
			}
			if p.err != nil {
				return
			}
		}
		return
	}
	seen := make(map[string]bool, len(names))
	for _, id := range names {
		p.checkBinding(id.Name, id.Sp.Start, strict)
		if seen[id.Name] && checkDup {
			p.failSemantic("Argument name clash", id.Sp.Start)
		}
		if p.err != nil {
			return
		}
		seen[id.Name] = true
	}
}

// parseStmtList parses statements up to end. With prologue set, its
// leading string literal statements are a directive prologue, and a
// "use strict" directive among them makes the code strict from there on;
// strictEnd is the end of such a directive, or 0. A legacy octal string
// before it is an error.
func (p *parser) parseStmtList(end tokenKind, prologue bool) (body []Stmt, strictEnd uint32) {
	// Accumulate non-EOF blocks in the reusable scratch stack and copy into the arena.
	p.legacySeen = false
	base := len(p.stmtScratch)
	if end == tokEOF && len(p.lex.src) >= 256 {
		body = make([]Stmt, 0, min(max(8, len(p.lex.src)/256), 256))
	}
	for p.cur.kind != end && p.cur.kind != tokEOF && p.err == nil {
		// Parse the statement, noting whether it may be a directive.
		directive := prologue && p.cur.kind == tokString
		p.using = usingFree
		if end == tokEOF {
			p.using = usingScriptTop
		}
		p.topLevel = end == tokEOF
		st := p.parseStmt()
		if p.err != nil {
			p.stmtScratch = p.stmtScratch[:base]
			return nil, 0
		}
		if st != nil {
			if end == tokEOF {
				body = append(body, st)
			} else {
				p.stmtScratch = append(p.stmtScratch, st)
			}
		}
		if !directive {
			prologue = false
			continue
		}

		// A directive is a lone string literal statement.
		es, ok := st.(*ExprStmt)
		if !ok {
			prologue = false
			continue
		}
		lit, ok := es.Expr.(*StrLit)
		if !ok {
			prologue = false
			continue
		}
		raw := p.lex.src[lit.Sp.Start:lit.Sp.End]
		if raw != "'use strict'" && raw != `"use strict"` {
			continue
		}
		if strictEnd == 0 {
			strictEnd = lit.Sp.End
		}
		p.strict = true
		if p.legacySeen {
			p.failLegacy(p.legacyTok)
		}
	}
	if end != tokEOF {
		body = p.arena.copyStmts(p.stmtScratch[base:])
		p.stmtScratch = p.stmtScratch[:base]
	}
	return body, strictEnd
}

// funcCtx describes the function whose body parseFuncBody reads.
type funcCtx struct {
	// params are the function's parameters, already parsed.
	params []FuncParam
	// name is the function's own name, bound inside it, or empty.
	name string
	// nameAt is the offset of name.
	nameAt uint32
	// isAsync and isGen mark an async or generator function.
	isAsync bool
	isGen   bool
	// unique forbids repeated parameter names, as in arrows and methods.
	unique bool
	// start is where oxc starts the function, which a misplaced "use
	// strict" reports: its async or function keyword, a method's parameter
	// list, an arrow's head.
	start uint32
	// bodyless marks a declaration or method, whose missing body oxc
	// reports as "Expected function body" at start; a function expression
	// without one fails at the token instead.
	bodyless bool
}

// parseFuncBody parses a function's block body in its async and generator
// context and in its mode: strict when the enclosing code is or the body's
// directive prologue says "use strict". It then checks the parameters and
// the name against that mode.
func (p *parser) parseFuncBody(fn funcCtx) *BlockStmt {
	// Read the body in the function's own context.
	outer := p.strict
	outerStatic := p.staticBlock
	p.staticBlock = false
	defer func() { p.staticBlock = outerStatic }()

	// Enter the function's async and generator context.
	p.inFunc++
	if fn.isAsync {
		p.inAsync++
	}
	if fn.bodyless && p.cur.kind != tokLBrace {
		p.fail("Expected function body", fn.start)
	}
	open := p.expect(tokLBrace)
	stmts, strictEnd := p.parseStmtList(tokRBrace, true)
	closeTok := p.expect(tokRBrace)

	// Leave the function's context, keeping the mode its body chose.
	strict := p.strict
	p.strict = outer
	if fn.isAsync {
		p.inAsync--
	}
	p.inFunc--
	if p.err != nil {
		return nil
	}

	// Check what preceded the body against the function's mode.
	p.checkParams(fn.params, strict, strictEnd, fn.unique, fn.start)
	if fn.name != "" {
		p.checkBinding(fn.name, fn.nameAt, strict)
	}
	if p.err != nil {
		return nil
	}
	return p.arena.blockStmt(BlockStmt{Sp: Span{Start: open.start, End: closeTok.end}, Body: stmts})
}

// parseSubStmt parses the body of an if, loop or label, where no
// declaration stands alone: no class, let, const, async or generator
// function. A plain function declaration may be an if branch or a label's
// body (allowFunc) in sloppy code only; a label inside an if or loop body
// may not label one (labelFunc false).
func (p *parser) parseSubStmt(allowFunc, labelFunc bool) Stmt {
	// Name the error for a declaration that needs a block. oxc parses the
	// declaration and refuses it after, so an error inside it comes first.
	at := p.cur.start
	var refused *CompileError
	switch {
	case p.cur.kind == tokClass, p.cur.kind == tokConst:
		refused = parseErrorAt(unexpectedToken(p.lex.src, at), at)
	case p.isContextual("let") && p.looksLikeLetDecl():
		// Here let names a variable unless a binding follows on its line,
		// and it never starts a statement before [.
		// acorn reads let as a name and fails at what follows it, or at
		// let itself before [, which no statement may start with.
		st := p.save()
		p.next()
		bracket := p.cur.kind == tokLBracket
		decl := bracket || !p.cur.lineBefore
		next := p.cur.start
		p.restore(st)
		if bracket {
			p.fail("Unexpected token", at)
			return nil
		}
		if decl {
			p.fail("Unexpected token", next)
			return nil
		}
		expr := p.parseExpr(true)
		if p.err != nil {
			return nil
		}
		p.consumeSemi()
		return p.arena.exprStmt(ExprStmt{Sp: expr.Span(), Expr: expr})
	case p.cur.kind == tokFunction:
		// A generator fails at its star, any other function at its keyword.
		st := p.save()
		p.next()
		gen := p.cur.kind == tokStar
		star := p.cur.start
		p.restore(st)
		if gen {
			refused = parseErrorAt(unexpectedToken(p.lex.src, star), star)
		} else if !allowFunc || p.strict {
			refused = parseErrorAt(unexpectedToken(p.lex.src, at), at)
		}
	case p.isContextual("async"):
		st := p.save()
		p.next()
		fn := p.cur.kind == tokFunction && !p.cur.lineBefore
		p.restore(st)
		if fn {
			refused = parseErrorAt("Async functions can only be declared at the top level or inside a block", at)
		}
	}

	// Parse the statement; a label's body inherits whether a function may
	// stand there.
	p.labelFunc = labelFunc
	p.using = usingNested
	st := p.parseStmt()
	if refused != nil {
		p.refuseAfter(refused)
	}
	return st
}

// refuseAfter records err, which oxc's parser records after the construct
// it refuses, unless the parse already stopped inside it.
func (p *parser) refuseAfter(err *CompileError) {
	if p.err == nil || (p.err == p.lexErr && p.lexFate == lexUnfailed) {
		p.recoverAt(err)
	}
}
