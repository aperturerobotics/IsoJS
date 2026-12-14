package syntax

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// Parser parses JavaScript and erasable TypeScript into an AST.
type Parser struct {
	lex      *Lexer
	src      string
	opts     ParseOptions
	cur      Token
	peek     Token
	hasPeek  bool
	err      *ParseError
	inFunc   int
	inAsync  int
	inGen    int
	inLoop   int
	inSwitch int
	noIn     bool
	depth    int
}

const maxParseDepth = 2048

// Parse lexes and parses src according to opts, returning the root Program or a ParseError.
func Parse(src string, opts ParseOptions) (*Program, *ParseError) {
	// Initialize parser state and advance to the first token.
	p := &Parser{
		lex:  NewLexer(src),
		src:  src,
		opts: opts,
	}
	p.next()
	return p.parseProgram()
}

func (p *Parser) next() Token {
	// Advance cur to peek (or scan a fresh token from the lexer).
	prev := p.cur
	if p.hasPeek {
		p.cur = p.peek
		p.hasPeek = false
	} else {
		p.cur = p.lex.Next()
	}
	if p.err == nil {
		if msg, off, ok := p.lex.Err(); ok {
			p.err = &ParseError{Message: msg, Offset: off}
		}
	}
	return prev
}

func (p *Parser) peekTok() Token {
	if !p.hasPeek {
		p.peek = p.lex.Next()
		p.hasPeek = true
	}
	return p.peek
}

func (p *Parser) fail(msg string, offset uint32) {
	if p.err == nil {
		p.err = &ParseError{Message: msg, Offset: offset}
	}
}

func (p *Parser) failCur(msg string) {
	p.fail(msg, p.cur.Span.Start)
}

func (p *Parser) expect(kind TokenKind) Token {
	if p.cur.Kind != kind {
		p.failCur(fmt.Sprintf("Unexpected token %q", p.cur.Raw))
		return p.cur
	}
	return p.next()
}

func (p *Parser) expectSemi() {
	// Consume an explicit semicolon or accept Automatic Semicolon Insertion (ASI).
	if p.cur.Kind == TokSemi {
		p.next()
		return
	}
	if p.cur.Kind == TokEOF || p.cur.Kind == TokRBrace || p.cur.LineBreak {
		return
	}
	p.failCur(fmt.Sprintf("Unexpected token %q", p.cur.Raw))
}

func (p *Parser) enterDepth() bool {
	p.depth++
	if p.depth > maxParseDepth {
		p.failCur("Maximum nesting depth exceeded")
		return false
	}
	return true
}

func (p *Parser) leaveDepth() {
	p.depth--
}

func (p *Parser) isIdentWord(word string) bool {
	return p.cur.Kind == TokIdent && !p.cur.Escaped && p.cur.Value == word
}

func (p *Parser) parseProgram() (*Program, *ParseError) {
	// Parse top-level statements until EOF or error.
	prog := &Program{
		Source: p.src,
		Span:   Span{Start: 0, End: uint32(len(p.src))},
	}
	for p.cur.Kind != TokEOF && p.err == nil {
		st := p.parseStmt()
		if st != nil {
			prog.Body = append(prog.Body, st)
		}
	}
	if p.err != nil {
		return nil, p.err
	}
	return prog, nil
}

func (p *Parser) parseStmt() Stmt {
	// Guard against deeply nested statements and dispatch on the leading token.
	if !p.enterDepth() {
		return nil
	}
	defer p.leaveDepth()

	// Check TypeScript-specific statement forms before standard JS statements.
	if p.opts.TypeScript {
		if tsStmt, ok := p.tryParseTSStmt(); ok {
			return tsStmt
		}
	}

	switch p.cur.Kind {
	case TokLBrace:
		return p.parseBlockStmt()
	case TokSemi:
		tok := p.next()
		return &EmptyStmt{Span: tok.Span}
	case TokVar:
		return p.parseVarDecl(true)
	case TokConst:
		if p.opts.TypeScript && p.peekTok().Kind == TokEnum {
			return p.parseTSEnum(true, false)
		}
		return p.parseVarDecl(true)
	case TokLet:
		if p.isLetDeclStart() {
			return p.parseVarDecl(true)
		}
		return p.parseExprOrLabeledStmt()
	case TokFunction:
		return &FuncDecl{Func: p.parseFuncNode(false, false, false)}
	case TokClass:
		return &ClassDecl{Class: p.parseClassNode(false, false, false, false)}
	case TokAt:
		return p.parseDecoratedClassStmt()
	case TokIf:
		return p.parseIfStmt()
	case TokWhile:
		return p.parseWhileStmt()
	case TokDo:
		return p.parseDoWhileStmt()
	case TokFor:
		return p.parseForStmt()
	case TokSwitch:
		return p.parseSwitchStmt()
	case TokTry:
		return p.parseTryStmt()
	case TokThrow:
		return p.parseThrowStmt()
	case TokReturn:
		return p.parseReturnStmt()
	case TokBreak:
		return p.parseBreakStmt()
	case TokContinue:
		return p.parseContinueStmt()
	case TokDebugger:
		tok := p.next()
		p.expectSemi()
		return &DebuggerStmt{Span: tok.Span}
	case TokWith:
		return p.parseWithStmt()
	case TokImport:
		return p.parseImportStmt()
	case TokExport:
		return p.parseExportStmt()
	case TokEnum:
		if p.opts.TypeScript {
			return p.parseTSEnum(false, false)
		}
		p.failCur("Unexpected token \"enum\"")
		return nil
	default:
		// Handle async function declarations.
		if p.isIdentWord("async") && p.peekTok().Kind == TokFunction && !p.peekTok().LineBreak {
			p.next()
			return &FuncDecl{Func: p.parseFuncNode(true, false, false)}
		}
		return p.parseExprOrLabeledStmt()
	}
}

func (p *Parser) isLetDeclStart() bool {
	// Look ahead one token to distinguish "let x" / "let [a]" / "let {a}" from expression "let".
	pk := p.peekTok()
	if pk.Kind == TokLBracket || pk.Kind == TokLBrace {
		return true
	}
	return (pk.Kind == TokIdent || pk.Kind == TokAwait || pk.Kind == TokYield) && !pk.LineBreak
}

func (p *Parser) parseBlockStmt() *BlockStmt {
	// Parse "{ stmt* }" block statement.
	start := p.expect(TokLBrace).Span.Start
	var body []Stmt
	for p.cur.Kind != TokRBrace && p.cur.Kind != TokEOF && p.err == nil {
		st := p.parseStmt()
		if st != nil {
			body = append(body, st)
		}
	}
	end := p.expect(TokRBrace).Span.End
	return &BlockStmt{Body: body, Span: Span{Start: start, End: end}}
}

func (p *Parser) parseVarDecl(consumeSemi bool) *VarDecl {
	// Parse var/let/const declarator list with optional TypeScript type annotations.
	tok := p.next()
	var kind VarKind
	switch tok.Kind {
	case TokVar:
		kind = VarKindVar
	case TokLet:
		kind = VarKindLet
	case TokConst:
		kind = VarKindConst
	}

	// Parse the comma-separated declarators until no comma follows.
	var decls []VarDeclarator
	for p.err == nil {
		pat := p.parseBindingPat()
		if p.opts.TypeScript {
			if p.cur.Kind == TokBang {
				p.next() // definite assignment assertion
			}
			if p.cur.Kind == TokColon {
				p.next()
				p.skipTSType()
			}
		}
		var init Expr
		end := pat.GetSpan().End
		if p.cur.Kind == TokAssign {
			p.next()
			init = p.parseAssignExpr()
			if init != nil {
				end = init.GetSpan().End
			}
		} else if kind == VarKindConst && consumeSemi {
			p.fail("Missing initializer in const declaration", pat.GetSpan().Start)
		}
		decls = append(decls, VarDeclarator{
			ID:   pat,
			Init: init,
			Span: Span{Start: pat.GetSpan().Start, End: end},
		})
		if p.cur.Kind != TokComma {
			break
		}
		p.next()
	}
	if consumeSemi {
		p.expectSemi()
	}
	end := tok.Span.End
	if len(decls) > 0 {
		end = decls[len(decls)-1].Span.End
	}
	return &VarDecl{Kind: kind, Decls: decls, Span: Span{Start: tok.Span.Start, End: end}}
}

func (p *Parser) parseIfStmt() Stmt {
	// Parse "if (test) consequent [else alternate]".
	start := p.expect(TokIf).Span.Start
	p.expect(TokLParen)
	test := p.parseExpr()
	p.expect(TokRParen)
	cons := p.parseStmt()

	// Compute the end of the span from the consequent and the optional else branch.
	var alt Stmt
	end := start
	if cons != nil {
		end = cons.GetSpan().End
	}
	if p.cur.Kind == TokElse {
		p.next()
		alt = p.parseStmt()
		if alt != nil {
			end = alt.GetSpan().End
		}
	}
	return &IfStmt{Test: test, Consequent: cons, Alternate: alt, Span: Span{Start: start, End: end}}
}

func (p *Parser) parseWhileStmt() Stmt {
	// Parse "while (test) body".
	start := p.expect(TokWhile).Span.Start
	p.expect(TokLParen)
	test := p.parseExpr()
	p.expect(TokRParen)
	p.inLoop++
	body := p.parseStmt()
	p.inLoop--

	// Extend the span to the end of the body.
	end := start
	if body != nil {
		end = body.GetSpan().End
	}
	return &WhileStmt{Test: test, Body: body, Span: Span{Start: start, End: end}}
}

func (p *Parser) parseDoWhileStmt() Stmt {
	// Parse "do body while (test)".
	start := p.expect(TokDo).Span.Start
	p.inLoop++
	body := p.parseStmt()
	p.inLoop--
	p.expect(TokWhile)
	p.expect(TokLParen)

	// Parse the parenthesized test and the optional trailing semicolon.
	test := p.parseExpr()
	end := p.expect(TokRParen).Span.End
	if p.cur.Kind == TokSemi {
		end = p.next().Span.End
	}
	return &DoWhileStmt{Body: body, Test: test, Span: Span{Start: start, End: end}}
}

func (p *Parser) parseForStmt() Stmt {
	// Parse for, for-in, for-of, and for-await-of statements.
	start := p.expect(TokFor).Span.Start
	isAwait := false
	if p.cur.Kind == TokAwait {
		isAwait = true
		p.next()
	}
	p.expect(TokLParen)

	// Case 1: variable declaration initializer ("for (let/const/var ...").
	if p.cur.Kind == TokVar || p.cur.Kind == TokConst || (p.cur.Kind == TokLet && p.isLetDeclStart()) {
		savedNoIn := p.noIn
		p.noIn = true
		decl := p.parseVarDecl(false)
		p.noIn = savedNoIn
		if p.cur.Kind == TokIn || p.isIdentWord("of") {
			return p.parseForInOfTail(start, isAwait, decl, nil, nil)
		}
		return p.parseClassicForTail(start, decl, nil)
	}

	// Case 2: empty initializer ("for (; ...").
	if p.cur.Kind == TokSemi {
		return p.parseClassicForTail(start, nil, nil)
	}

	// Case 3: expression or destructuring pattern initializer.
	savedNoIn := p.noIn
	p.noIn = true
	initExpr := p.parseExpr()
	p.noIn = savedNoIn
	if p.cur.Kind == TokIn || p.isIdentWord("of") {
		pat, exprTarget := p.exprToForLeft(initExpr)
		return p.parseForInOfTail(start, isAwait, nil, pat, exprTarget)
	}
	return p.parseClassicForTail(start, nil, initExpr)
}

func (p *Parser) parseForInOfTail(start uint32, isAwait bool, decl *VarDecl, pat Pat, exprTarget Expr) Stmt {
	// Parse the right-hand side and body of a for-in or for-of loop.
	isOf := p.isIdentWord("of")
	p.next() // consume 'in' or 'of'
	var right Expr
	if isOf {
		right = p.parseAssignExpr()
	} else {
		right = p.parseExpr()
	}

	// Parse the closing parenthesis and the loop body with loop context active.
	p.expect(TokRParen)
	p.inLoop++
	body := p.parseStmt()
	p.inLoop--

	// Extend the span to the end of the body.
	end := start
	if body != nil {
		end = body.GetSpan().End
	}
	if isOf {
		return &ForOfStmt{
			Await:    isAwait,
			LeftDecl: decl,
			LeftPat:  pat,
			LeftExpr: exprTarget,
			Right:    right,
			Body:     body,
			Span:     Span{Start: start, End: end},
		}
	}
	return &ForInStmt{
		LeftDecl: decl,
		LeftPat:  pat,
		LeftExpr: exprTarget,
		Right:    right,
		Body:     body,
		Span:     Span{Start: start, End: end},
	}
}

func (p *Parser) parseClassicForTail(start uint32, initDecl *VarDecl, initExpr Expr) Stmt {
	// Parse "; test; update) body" for a C-style for loop.
	p.expect(TokSemi)
	var test Expr
	if p.cur.Kind != TokSemi {
		test = p.parseExpr()
	}

	// Parse the optional update clause.
	p.expect(TokSemi)
	var update Expr
	if p.cur.Kind != TokRParen {
		update = p.parseExpr()
	}

	// Parse the closing parenthesis and the loop body with loop context active.
	p.expect(TokRParen)
	p.inLoop++
	body := p.parseStmt()
	p.inLoop--

	// Extend the span to the end of the body.
	end := start
	if body != nil {
		end = body.GetSpan().End
	}
	return &ForStmt{
		InitDecl: initDecl,
		InitExpr: initExpr,
		Test:     test,
		Update:   update,
		Body:     body,
		Span:     Span{Start: start, End: end},
	}
}

func (p *Parser) parseSwitchStmt() Stmt {
	// Parse "switch (discriminant) { case ...: default: }".
	start := p.expect(TokSwitch).Span.Start
	p.expect(TokLParen)
	disc := p.parseExpr()
	p.expect(TokRParen)
	p.expect(TokLBrace)

	// Parse the case and default clauses until the closing brace.
	p.inSwitch++
	var cases []SwitchCase
	for p.cur.Kind != TokRBrace && p.cur.Kind != TokEOF && p.err == nil {
		cStart := p.cur.Span.Start
		var test Expr
		if p.cur.Kind == TokCase {
			p.next()
			test = p.parseExpr()
			p.expect(TokColon)
		} else if p.cur.Kind == TokDefault {
			p.next()
			p.expect(TokColon)
		} else {
			p.failCur("Expected 'case' or 'default' in switch")
			break
		}
		var cons []Stmt
		for p.cur.Kind != TokCase && p.cur.Kind != TokDefault && p.cur.Kind != TokRBrace && p.cur.Kind != TokEOF && p.err == nil {
			st := p.parseStmt()
			if st != nil {
				cons = append(cons, st)
			}
		}
		end := p.cur.Span.Start
		if len(cons) > 0 {
			end = cons[len(cons)-1].GetSpan().End
		}
		cases = append(cases, SwitchCase{Test: test, Consequent: cons, Span: Span{Start: cStart, End: end}})
	}
	p.inSwitch--
	end := p.expect(TokRBrace).Span.End
	return &SwitchStmt{Discriminant: disc, Cases: cases, Span: Span{Start: start, End: end}}
}

func (p *Parser) parseTryStmt() Stmt {
	// Parse "try { ... } [catch [(e)] { ... }] [finally { ... }]".
	start := p.expect(TokTry).Span.Start
	block := p.parseBlockStmt()
	var handler *CatchClause
	var finalizer *BlockStmt
	end := block.Span.End

	// Parse the optional catch clause and its optional binding.
	if p.cur.Kind == TokCatch {
		cStart := p.next().Span.Start
		var param Pat
		if p.cur.Kind == TokLParen {
			p.next()
			param = p.parseBindingPat()
			if p.opts.TypeScript && p.cur.Kind == TokColon {
				p.next()
				p.skipTSType()
			}
			p.expect(TokRParen)
		}
		cBody := p.parseBlockStmt()
		handler = &CatchClause{Param: param, Body: cBody, Span: Span{Start: cStart, End: cBody.Span.End}}
		end = cBody.Span.End
	}
	if p.cur.Kind == TokFinally {
		p.next()
		finalizer = p.parseBlockStmt()
		end = finalizer.Span.End
	}
	if handler == nil && finalizer == nil {
		p.fail("Missing catch or finally after try", start)
	}
	return &TryStmt{Block: block, Handler: handler, Finalizer: finalizer, Span: Span{Start: start, End: end}}
}

func (p *Parser) parseThrowStmt() Stmt {
	// Parse "throw expr;".
	tok := p.expect(TokThrow)
	if p.cur.LineBreak {
		p.fail("Illegal newline after throw", tok.Span.Start)
		return nil
	}
	arg := p.parseExpr()
	p.expectSemi()
	end := tok.Span.End
	if arg != nil {
		end = arg.GetSpan().End
	}
	return &ThrowStmt{Arg: arg, Span: Span{Start: tok.Span.Start, End: end}}
}

func (p *Parser) parseReturnStmt() Stmt {
	// Parse "return [expr];".
	tok := p.expect(TokReturn)
	var arg Expr
	end := tok.Span.End
	if p.cur.Kind != TokSemi && p.cur.Kind != TokRBrace && p.cur.Kind != TokEOF && !p.cur.LineBreak {
		arg = p.parseExpr()
		if arg != nil {
			end = arg.GetSpan().End
		}
	}
	p.expectSemi()
	return &ReturnStmt{Arg: arg, Span: Span{Start: tok.Span.Start, End: end}}
}

func (p *Parser) parseBreakStmt() Stmt {
	// Parse "break [label];".
	tok := p.expect(TokBreak)
	label := ""
	end := tok.Span.End
	if !p.cur.LineBreak && p.cur.Kind == TokIdent {
		lt := p.next()
		label = lt.Value
		end = lt.Span.End
	}
	p.expectSemi()
	return &BreakStmt{Label: label, Span: Span{Start: tok.Span.Start, End: end}}
}

func (p *Parser) parseContinueStmt() Stmt {
	// Parse "continue [label];".
	tok := p.expect(TokContinue)
	label := ""
	end := tok.Span.End
	if !p.cur.LineBreak && p.cur.Kind == TokIdent {
		lt := p.next()
		label = lt.Value
		end = lt.Span.End
	}
	p.expectSemi()
	return &ContinueStmt{Label: label, Span: Span{Start: tok.Span.Start, End: end}}
}

func (p *Parser) parseWithStmt() Stmt {
	// Parse "with (object) body" so the compiler can reject or handle it uniformly.
	start := p.expect(TokWith).Span.Start
	p.expect(TokLParen)
	obj := p.parseExpr()
	p.expect(TokRParen)
	body := p.parseStmt()
	end := start
	if body != nil {
		end = body.GetSpan().End
	}
	return &WithStmt{Object: obj, Body: body, Span: Span{Start: start, End: end}}
}

func (p *Parser) parseExprOrLabeledStmt() Stmt {
	// Distinguish "label: stmt" from a plain expression statement.
	if (p.cur.Kind == TokIdent || p.cur.Kind == TokAwait || p.cur.Kind == TokYield) && p.peekTok().Kind == TokColon {
		lbl := p.next()
		p.next() // consume ':'
		body := p.parseStmt()
		end := lbl.Span.End
		if body != nil {
			end = body.GetSpan().End
		}
		return &LabeledStmt{Label: lbl.Value, Body: body, Span: Span{Start: lbl.Span.Start, End: end}}
	}
	expr := p.parseExpr()
	p.expectSemi()
	if expr == nil {
		return nil
	}
	return &ExprStmt{Expr: expr, Span: expr.GetSpan()}
}

func (p *Parser) parseImportStmt() Stmt {
	// Parse import statement (including TS "import type" and dynamic "import(...)").
	if p.peekTok().Kind == TokLParen || p.peekTok().Kind == TokDot {
		return p.parseExprOrLabeledStmt()
	}
	start := p.expect(TokImport).Span.Start
	typeOnly := false
	if p.opts.TypeScript && p.isIdentWord("type") {
		typeOnly = true
		p.next()
	}

	// Skip tokens until the end of the import statement.
	for p.cur.Kind != TokEOF && p.cur.Kind != TokSemi && p.err == nil {
		if p.cur.Kind == TokString {
			p.next()
			break
		}
		p.next()
	}
	p.expectSemi()
	return &ImportDecl{TypeOnly: typeOnly, Span: Span{Start: start, End: p.cur.Span.Start}}
}

func (p *Parser) parseExportStmt() Stmt {
	// Parse export statement (including TS "export type" and "export interface").
	start := p.expect(TokExport).Span.Start
	if p.opts.TypeScript && p.isIdentWord("type") && p.peekTok().Kind != TokAssign {
		p.next()
		if p.cur.Kind == TokLBrace {
			p.skipBalanced(TokLBrace, TokRBrace)
			if p.isIdentWord("from") {
				p.next()
				if p.cur.Kind == TokString {
					p.next()
				}
			}
			p.expectSemi()
			return &ExportDecl{TypeOnly: true, Span: Span{Start: start, End: p.cur.Span.Start}}
		}
		// export type Foo = ...
		p.skipToStmtEnd()
		return &ExportDecl{TypeOnly: true, Span: Span{Start: start, End: p.cur.Span.Start}}
	}
	if p.opts.TypeScript && p.isIdentWord("interface") {
		p.parseTSInterface()
		return &ExportDecl{TypeOnly: true, Span: Span{Start: start, End: p.cur.Span.Start}}
	}

	// Non-type export: skip or parse wrapped decl so the compiler rejects it cleanly.
	p.skipToStmtEnd()
	return &ExportDecl{TypeOnly: false, Span: Span{Start: start, End: p.cur.Span.Start}}
}

// ---------- Functions & Classes ----------

func (p *Parser) parseFuncNode(isAsync, isExpr, isMethod bool) *FuncNode {
	// Parse function header, optional TS type params/annotations, parameter list, and body.
	start := p.cur.Span.Start
	if !isMethod {
		p.expect(TokFunction)
	}
	isGen := false
	if p.cur.Kind == TokStar {
		isGen = true
		p.next()
	}

	// Parse the optional function name, which methods do not have.
	var id *IdentPat
	if !isMethod && (p.cur.Kind == TokIdent || p.cur.Kind == TokAwait || p.cur.Kind == TokYield) {
		tok := p.next()
		id = &IdentPat{Name: tok.Value, SymbolID: NoSymbol, Span: tok.Span}
	}
	if p.opts.TypeScript && p.cur.Kind == TokLt {
		p.skipTSTypeParams()
	}

	// Parse the parameter list and skip an optional TypeScript return type.
	params := p.parseParamList(false)
	if p.opts.TypeScript && p.cur.Kind == TokColon {
		p.next()
		p.skipTSType()
	}

	// Support bodyless TypeScript overload signatures.
	var body *BlockStmt
	end := p.cur.Span.Start
	if p.opts.TypeScript && p.cur.Kind != TokLBrace {
		p.expectSemi()
	} else {
		p.inFunc++
		if isAsync {
			p.inAsync++
		}
		if isGen {
			p.inGen++
		}
		body = p.parseBlockStmt()
		if isGen {
			p.inGen--
		}
		if isAsync {
			p.inAsync--
		}
		p.inFunc--
		end = body.Span.End
	}
	_ = isExpr
	return &FuncNode{
		ID:        id,
		Params:    params,
		Body:      body,
		Async:     isAsync,
		Generator: isGen,
		Span:      Span{Start: start, End: end},
	}
}

func (p *Parser) parseParamList(allowParamProps bool) []Param {
	// Parse "(param, ...rest)" parameter list, stripping TS parameter types and modifiers.
	p.expect(TokLParen)
	var params []Param
	for p.cur.Kind != TokRParen && p.cur.Kind != TokEOF && p.err == nil {
		// Skip TypeScript "this: Type" fake parameter.
		if p.opts.TypeScript && p.cur.Kind == TokThis && p.peekTok().Kind == TokColon {
			p.next()
			p.next()
			p.skipTSType()
			if p.cur.Kind == TokComma {
				p.next()
			}
			continue
		}
		// Skip TS decorators or access modifiers on parameters.
		for p.cur.Kind == TokAt {
			p.skipDecorator()
		}
		if p.opts.TypeScript && allowParamProps {
			for p.isTSModifier() {
				p.next()
			}
		}

		pStart := p.cur.Span.Start
		rest := false
		if p.cur.Kind == TokDotDotDot {
			rest = true
			p.next()
		}
		pat := p.parseBindingPat()
		if p.opts.TypeScript {
			if p.cur.Kind == TokQuestion {
				p.next()
			}
			if p.cur.Kind == TokColon {
				p.next()
				p.skipTSType()
			}
		}
		end := pat.GetSpan().End
		if !rest && p.cur.Kind == TokAssign {
			p.next()
			def := p.parseAssignExpr()
			if def != nil {
				end = def.GetSpan().End
			}
			pat = &AssignPat{Left: pat, Right: def, Span: Span{Start: pStart, End: end}}
		}
		params = append(params, Param{Pat: pat, Rest: rest, Span: Span{Start: pStart, End: end}})
		if p.cur.Kind != TokComma {
			break
		}
		p.next()
	}
	p.expect(TokRParen)
	return params
}

func (p *Parser) parseDecoratedClassStmt() Stmt {
	// Skip leading decorators and parse the decorated class declaration.
	for p.cur.Kind == TokAt {
		p.skipDecorator()
	}
	abstract := false
	if p.opts.TypeScript && p.isIdentWord("abstract") {
		abstract = true
		p.next()
	}
	return &ClassDecl{Class: p.parseClassNode(false, abstract, false, true)}
}

func (p *Parser) parseClassNode(isExpr, abstract, declare, decorated bool) *ClassNode {
	// Parse "class [Name] [extends Super] { members... }".
	start := p.expect(TokClass).Span.Start
	var id *IdentPat
	if p.cur.Kind == TokIdent && !p.isIdentWord("implements") {
		tok := p.next()
		id = &IdentPat{Name: tok.Value, SymbolID: NoSymbol, Span: tok.Span}
	}
	if p.opts.TypeScript && p.cur.Kind == TokLt {
		p.skipTSTypeParams()
	}
	var superExpr Expr
	if p.cur.Kind == TokExtends {
		p.next()
		superExpr = p.parseLeftHandSideExpr()
		if p.opts.TypeScript && p.cur.Kind == TokLt {
			p.skipTSTypeArgs()
		}
	}
	if p.opts.TypeScript && p.isIdentWord("implements") {
		p.next()
		for p.cur.Kind != TokLBrace && p.cur.Kind != TokEOF && p.err == nil {
			p.next()
		}
	}

	// Parse class elements until the closing brace, noting constructor parameter properties.
	p.expect(TokLBrace)
	var body []ClassElem
	hasParamProps := false
	for p.cur.Kind != TokRBrace && p.cur.Kind != TokEOF && p.err == nil {
		if p.cur.Kind == TokSemi {
			p.next()
			continue
		}
		elem, paramProps := p.parseClassElem()
		if paramProps {
			hasParamProps = true
		}
		body = append(body, elem)
	}
	end := p.expect(TokRBrace).Span.End
	_ = isExpr
	return &ClassNode{
		ID:              id,
		Super:           superExpr,
		Body:            body,
		Abstract:        abstract,
		Declare:         declare,
		Decorated:       decorated,
		ParamProperties: hasParamProps,
		Span:            Span{Start: start, End: end},
	}
}

func (p *Parser) parseClassElem() (ClassElem, bool) {
	// Parse a class method, constructor, getter, setter, field, or static block.
	start := p.cur.Span.Start
	decorated := false
	for p.cur.Kind == TokAt {
		decorated = true
		p.skipDecorator()
	}

	// Collect leading modifiers (static, public/private/protected, readonly, override, abstract, declare).
	isStatic, isAbstract, isDeclare := false, false, false
	for {
		if p.isIdentWord("static") && p.peekTok().Kind != TokLParen && p.peekTok().Kind != TokAssign && p.peekTok().Kind != TokSemi && p.peekTok().Kind != TokColon {
			isStatic = true
			p.next()
			continue
		}
		if p.opts.TypeScript && p.isTSModifier() && p.peekTok().Kind != TokLParen && p.peekTok().Kind != TokAssign && p.peekTok().Kind != TokSemi &&
			p.peekTok().Kind != TokColon {
			if p.isIdentWord("abstract") {
				isAbstract = true
			}
			if p.isIdentWord("declare") {
				isDeclare = true
			}
			p.next()
			continue
		}
		break
	}

	// Static initialization block: static { ... }
	if isStatic && p.cur.Kind == TokLBrace {
		blk := p.parseBlockStmt()
		return ClassElem{
			Kind:       ClassStaticBlockKind,
			Static:     true,
			StaticBody: blk,
			Span:       Span{Start: start, End: blk.Span.End},
		}, false
	}

	// TypeScript index signature: [key: string]: any;
	if p.opts.TypeScript && p.cur.Kind == TokLBracket && p.looksLikeIndexSignature() {
		p.skipBalanced(TokLBracket, TokRBracket)
		if p.cur.Kind == TokColon {
			p.next()
			p.skipTSType()
		}
		p.expectSemi()
		return ClassElem{Kind: ClassIndexSigKind, Static: isStatic, Span: Span{Start: start, End: p.cur.Span.Start}}, false
	}

	// Method modifiers: async, *, get, set.
	isAsync := false
	isGen := false
	kind := ClassMethodKind
	if p.isIdentWord("async") && !p.peekTok().LineBreak && p.peekTok().Kind != TokLParen && p.peekTok().Kind != TokAssign && p.peekTok().Kind != TokSemi &&
		p.peekTok().Kind != TokColon {
		isAsync = true
		p.next()
	}
	if p.cur.Kind == TokStar {
		isGen = true
		p.next()
	}
	if !isAsync && !isGen && (p.isIdentWord("get") || p.isIdentWord("set")) {
		pk := p.peekTok().Kind
		if pk != TokLParen && pk != TokAssign && pk != TokSemi && pk != TokColon && pk != TokRBrace {
			if p.isIdentWord("get") {
				kind = ClassGetterKind
			} else {
				kind = ClassSetterKind
			}
			p.next()
		}
	}

	// Parse property key (computed, private, identifier/keyword, string, or number).
	keyStart := p.cur.Span.Start
	key, computed, isPrivate := p.parsePropKey()
	if p.opts.TypeScript && (p.cur.Kind == TokQuestion || p.cur.Kind == TokBang) {
		p.next()
	}
	if p.opts.TypeScript && p.cur.Kind == TokLt {
		p.skipTSTypeParams()
	}

	// Distinguish method vs field by presence of '('.
	if p.cur.Kind == TokLParen {
		isCtor := !isStatic && !computed && !isPrivate && kind == ClassMethodKind
		if isCtor {
			if id, ok := key.(*IdentExpr); ok && id.Name == "constructor" {
				kind = ClassConstructorKind
			} else if sl, ok := key.(*StrLit); ok && sl.Value == "constructor" {
				kind = ClassConstructorKind
			}
		}
		paramProps := false
		if kind == ClassConstructorKind && p.opts.TypeScript {
			paramProps = p.hasParamPropertiesAhead()
		}
		params := p.parseParamList(kind == ClassConstructorKind)
		if p.opts.TypeScript && p.cur.Kind == TokColon {
			p.next()
			p.skipTSType()
		}
		var body *BlockStmt
		end := p.cur.Span.Start
		if p.opts.TypeScript && p.cur.Kind != TokLBrace {
			p.expectSemi()
		} else {
			p.inFunc++
			if isAsync {
				p.inAsync++
			}
			if isGen {
				p.inGen++
			}
			body = p.parseBlockStmt()
			if isGen {
				p.inGen--
			}
			if isAsync {
				p.inAsync--
			}
			p.inFunc--
			end = body.Span.End
		}
		fn := &FuncNode{
			Params:    params,
			Body:      body,
			Async:     isAsync,
			Generator: isGen,
			Span:      Span{Start: start, End: end},
		}
		return ClassElem{
			Kind:      kind,
			Key:       key,
			Computed:  computed,
			Static:    isStatic,
			Private:   isPrivate,
			Abstract:  isAbstract,
			Declare:   isDeclare,
			Decorated: decorated,
			Func:      fn,
			KeyStart:  keyStart,
			Span:      Span{Start: start, End: end},
		}, paramProps
	}

	// Class field declaration.
	if p.opts.TypeScript && p.cur.Kind == TokColon {
		p.next()
		p.skipTSType()
	}
	var val Expr
	end := key.GetSpan().End
	if p.cur.Kind == TokAssign {
		p.next()
		val = p.parseAssignExpr()
		if val != nil {
			end = val.GetSpan().End
		}
	}
	p.expectSemi()
	return ClassElem{
		Kind:      ClassFieldKind,
		Key:       key,
		Computed:  computed,
		Static:    isStatic,
		Private:   isPrivate,
		Abstract:  isAbstract,
		Declare:   isDeclare,
		Decorated: decorated,
		Value:     val,
		KeyStart:  keyStart,
		Span:      Span{Start: start, End: end},
	}, false
}

// ---------- TypeScript Erasable Helpers ----------

func (p *Parser) tryParseTSStmt() (Stmt, bool) {
	// Recognize TypeScript type aliases, interfaces, ambient declare, abstract classes, and namespaces.
	if p.isIdentWord("type") && p.peekTok().Kind == TokIdent && !p.peekTok().LineBreak {
		start := p.next().Span.Start
		p.next() // name
		if p.cur.Kind == TokLt {
			p.skipTSTypeParams()
		}
		if p.cur.Kind == TokAssign {
			p.next()
			p.skipTSType()
		}
		p.expectSemi()
		return &TSErasedStmt{Kind: "type", Span: Span{Start: start, End: p.cur.Span.Start}}, true
	}
	if p.isIdentWord("interface") && p.peekTok().Kind == TokIdent && !p.peekTok().LineBreak {
		return p.parseTSInterface(), true
	}
	if p.isIdentWord("declare") && !p.peekTok().LineBreak {
		start := p.next().Span.Start
		p.skipToStmtEnd()
		return &TSErasedStmt{Kind: "declare", Span: Span{Start: start, End: p.cur.Span.Start}}, true
	}
	if p.isIdentWord("abstract") && p.peekTok().Kind == TokClass && !p.peekTok().LineBreak {
		p.next()
		return &ClassDecl{Class: p.parseClassNode(false, true, false, false)}, true
	}
	if (p.isIdentWord("namespace") || p.isIdentWord("module")) && !p.peekTok().LineBreak {
		pk := p.peekTok().Kind
		if pk == TokIdent || pk == TokString {
			start := p.next().Span.Start
			p.next()
			for p.cur.Kind == TokDot {
				p.next()
				p.next()
			}
			typeOnly := true
			if p.cur.Kind == TokLBrace {
				typeOnly = p.skipTSNamespaceBody()
			}
			return &TSNamespaceDecl{TypeOnly: typeOnly, Span: Span{Start: start, End: p.cur.Span.Start}}, true
		}
	}
	return nil, false
}

func (p *Parser) parseTSInterface() Stmt {
	// Skip "interface Name<T> extends Base { ... }".
	start := p.next().Span.Start
	for p.cur.Kind != TokLBrace && p.cur.Kind != TokEOF && p.err == nil {
		p.next()
	}
	if p.cur.Kind == TokLBrace {
		p.skipBalanced(TokLBrace, TokRBrace)
	}
	return &TSErasedStmt{Kind: "interface", Span: Span{Start: start, End: p.cur.Span.Start}}
}

func (p *Parser) parseTSEnum(isConst, isDeclare bool) Stmt {
	// Parse TypeScript enum / const enum so the compiler can reject non-ambient enums.
	start := p.cur.Span.Start
	if isConst {
		p.next()
	}
	p.expect(TokEnum)
	if p.cur.Kind == TokIdent {
		p.next()
	}
	if p.cur.Kind == TokLBrace {
		p.skipBalanced(TokLBrace, TokRBrace)
	}
	return &TSEnumDecl{Const: isConst, Declare: isDeclare, Span: Span{Start: start, End: p.cur.Span.Start}}
}

func (p *Parser) skipTSNamespaceBody() bool {
	// Skip a namespace body and report whether it contains only type declarations.
	p.expect(TokLBrace)
	typeOnly := true
	depth := 1
	for depth > 0 && p.cur.Kind != TokEOF {
		if p.cur.Kind == TokLBrace {
			depth++
		} else if p.cur.Kind == TokRBrace {
			depth--
			if depth == 0 {
				p.next()
				break
			}
		} else if depth == 1 && (p.cur.Kind == TokVar || p.cur.Kind == TokLet || p.cur.Kind == TokConst || p.cur.Kind == TokFunction || p.cur.Kind == TokClass) {
			typeOnly = false
		}
		p.next()
	}
	return typeOnly
}

func (p *Parser) isTSModifier() bool {
	if p.cur.Kind != TokIdent || p.cur.Escaped {
		return false
	}
	switch p.cur.Value {
	case "public", "private", "protected", "readonly", "override", "abstract", "declare":
		return true
	}
	return false
}

func (p *Parser) skipDecorator() {
	// Skip "@expr" decorator syntax.
	p.expect(TokAt)
	if p.cur.Kind == TokLParen {
		p.skipBalanced(TokLParen, TokRParen)
		return
	}
	for p.cur.Kind == TokIdent || p.cur.Kind == TokDot {
		p.next()
	}
	if p.cur.Kind == TokLParen {
		p.skipBalanced(TokLParen, TokRParen)
	}
}

func (p *Parser) skipBalanced(open, close TokenKind) {
	// Skip a balanced pair of delimiters such as { ... } or ( ... ).
	if p.cur.Kind != open {
		return
	}
	depth := 0
	for p.cur.Kind != TokEOF {
		if p.cur.Kind == TokTemplateHead {
			p.skipTemplate()
			continue
		}
		if p.cur.Kind == open {
			depth++
		} else if p.cur.Kind == close {
			depth--
			if depth == 0 {
				p.next()
				return
			}
		}
		p.next()
	}
}

// skipTemplate skips a template literal whose head is the current token. The
// lexer cannot tell a substitution's closing brace from any other, so each
// continuation is rescanned explicitly, as parseTemplate does.
func (p *Parser) skipTemplate() {
	// Skip each substitution up to its closing brace, then rescan the next element.
	for p.cur.Kind == TokTemplateHead || p.cur.Kind == TokTemplateMid {
		p.next()
		depth := 0
		for p.cur.Kind != TokEOF {
			if p.cur.Kind == TokTemplateHead {
				p.skipTemplate()
				continue
			}
			if p.cur.Kind == TokLBrace {
				depth++
			} else if p.cur.Kind == TokRBrace {
				if depth == 0 {
					break
				}
				depth--
			}
			p.next()
		}
		if p.cur.Kind != TokRBrace {
			return
		}
		p.hasPeek = false
		p.cur = p.lex.ScanTemplateContinuation(int(p.cur.Span.Start))
	}

	// Consume the tail element.
	p.next()
}

func (p *Parser) skipTSTypeParams() {
	// Skip generic parameter list "<T, U extends V = W>".
	if p.cur.Kind != TokLt {
		return
	}
	depth := 0
	for p.cur.Kind != TokEOF {
		switch p.cur.Kind {
		case TokLt:
			depth++
		case TokGt:
			depth--
			if depth == 0 {
				p.next()
				return
			}
		case TokGtGt:
			depth -= 2
			if depth <= 0 {
				p.next()
				return
			}
		case TokGtGtGt:
			depth -= 3
			if depth <= 0 {
				p.next()
				return
			}
		case TokLBrace:
			p.skipBalanced(TokLBrace, TokRBrace)
			continue
		case TokLParen:
			p.skipBalanced(TokLParen, TokRParen)
			continue
		case TokLBracket:
			p.skipBalanced(TokLBracket, TokRBracket)
			continue
		}
		p.next()
	}
}

func (p *Parser) skipTSTypeArgs() {
	p.skipTSTypeParams()
}

func (p *Parser) skipTSType() {
	// Skip a TypeScript type annotation up to the enclosing expression/statement boundary.
	parenDepth, braceDepth, bracketDepth, angleDepth := 0, 0, 0, 0
	for p.cur.Kind != TokEOF {
		if parenDepth == 0 && braceDepth == 0 && bracketDepth == 0 && angleDepth == 0 {
			switch p.cur.Kind {
			case TokComma, TokSemi, TokRParen, TokRBracket, TokRBrace, TokAssign, TokLBrace:
				if p.cur.Kind == TokLBrace {
					// Distinguish function body '{' from object type literal '{ a: number }'.
					if !p.looksLikeObjectType() {
						return
					}
				} else {
					return
				}
			}
			if p.cur.LineBreak && (p.cur.Kind == TokReturn || p.cur.Kind == TokConst || p.cur.Kind == TokLet || p.cur.Kind == TokVar || p.cur.Kind == TokFunction ||
				p.cur.Kind == TokClass || p.cur.Kind == TokIf || p.cur.Kind == TokFor || p.cur.Kind == TokWhile) {
				return
			}
		}
		switch p.cur.Kind {
		case TokLParen:
			parenDepth++
		case TokRParen:
			if parenDepth == 0 {
				return
			}
			parenDepth--
		case TokLBrace:
			braceDepth++
		case TokRBrace:
			if braceDepth == 0 {
				return
			}
			braceDepth--
		case TokLBracket:
			bracketDepth++
		case TokRBracket:
			if bracketDepth == 0 {
				return
			}
			bracketDepth--
		case TokLt:
			angleDepth++
		case TokGt:
			if angleDepth > 0 {
				angleDepth--
			} else if parenDepth == 0 && braceDepth == 0 && bracketDepth == 0 {
				return
			}
		case TokGtGt:
			if angleDepth >= 2 {
				angleDepth -= 2
			} else if angleDepth == 1 {
				angleDepth = 0
			}
		}
		p.next()
	}
}

func (p *Parser) looksLikeObjectType() bool {
	// Heuristic: an object type literal has "{ }" or "{ ident : ..." or "{ [ ... ]: ...".
	pk := p.peekTok()
	return pk.Kind == TokRBrace || pk.Kind == TokLBracket
}

func (p *Parser) looksLikeIndexSignature() bool {
	// Save lexer position to check for "[ident: Type]".
	savedPos := p.lex.Pos()
	savedCur := p.cur
	savedPeek := p.peek
	savedHasPeek := p.hasPeek
	savedErr, savedLexErr, savedLexErrPos := p.err, p.lex.err, p.lex.errPos
	defer func() {
		p.lex.SetPos(savedPos)
		p.cur = savedCur
		p.peek = savedPeek
		p.hasPeek = savedHasPeek
		p.err, p.lex.err, p.lex.errPos = savedErr, savedLexErr, savedLexErrPos
	}()
	p.next() // skip '['
	if p.cur.Kind == TokIdent && p.peekTok().Kind == TokColon {
		return true
	}
	return false
}

func (p *Parser) hasParamPropertiesAhead() bool {
	// Save lexer position to scan constructor parameters for public/private/protected/readonly.
	savedPos := p.lex.Pos()
	savedCur := p.cur
	savedPeek := p.peek
	savedHasPeek := p.hasPeek
	savedErr, savedLexErr, savedLexErrPos := p.err, p.lex.err, p.lex.errPos

	// Restore the saved lexer state on return and require an opening parenthesis.
	defer func() {
		p.lex.SetPos(savedPos)
		p.cur = savedCur
		p.peek = savedPeek
		p.hasPeek = savedHasPeek
		p.err, p.lex.err, p.lex.errPos = savedErr, savedLexErr, savedLexErrPos
	}()
	if p.cur.Kind != TokLParen {
		return false
	}

	// Scan the balanced parameters for a property modifier at depth one.
	p.next()
	depth := 1
	for depth > 0 && p.cur.Kind != TokEOF {
		if p.cur.Kind == TokLParen {
			depth++
		} else if p.cur.Kind == TokRParen {
			depth--
		} else if depth == 1 && p.cur.Kind == TokIdent && !p.cur.Escaped {
			switch p.cur.Value {
			case "public", "private", "protected", "readonly":
				return true
			}
		}
		p.next()
	}
	return false
}

func (p *Parser) skipToStmtEnd() {
	// Skip tokens to the end of the current statement (handling balanced braces).
	for p.cur.Kind != TokEOF {
		if p.cur.Kind == TokSemi {
			p.next()
			return
		}
		if p.cur.Kind == TokLBrace {
			p.skipBalanced(TokLBrace, TokRBrace)
			return
		}
		if p.cur.LineBreak {
			return
		}
		p.next()
	}
}

// ParseNumber parses a JS numeric literal string (decimal, hex, octal, binary, with '_' separators).
func ParseNumber(raw string) (float64, error) {
	// Strip numeric separators and dispatch on base prefix.
	s := strings.ReplaceAll(raw, "_", "")
	if len(s) >= 2 && s[0] == '0' {
		switch s[1] {
		case 'x', 'X':
			u, err := strconv.ParseUint(s[2:], 16, 64)
			if err == nil {
				return float64(u), nil
			}
			f, _, err2 := new(big.Float).Parse(s, 0)
			if err2 != nil {
				return 0, err2
			}
			v, _ := f.Float64()
			return v, nil
		case 'o', 'O':
			u, err := strconv.ParseUint(s[2:], 8, 64)
			if err == nil {
				return float64(u), nil
			}
			i, ok := new(big.Int).SetString(s[2:], 8)
			if !ok {
				return 0, fmt.Errorf("invalid octal literal %q", raw)
			}
			v, _ := new(big.Float).SetInt(i).Float64()
			return v, nil
		case 'b', 'B':
			u, err := strconv.ParseUint(s[2:], 2, 64)
			if err == nil {
				return float64(u), nil
			}
			i, ok := new(big.Int).SetString(s[2:], 2)
			if !ok {
				return 0, fmt.Errorf("invalid binary literal %q", raw)
			}
			v, _ := new(big.Float).SetInt(i).Float64()
			return v, nil
		}
	}
	return strconv.ParseFloat(s, 64)
}

// ParseBigInt parses a JS BigInt literal (including trailing 'n' and '_' separators).
func ParseBigInt(raw string) (*big.Int, error) {
	// Strip trailing 'n' and '_' separators, then parse with auto-base detection.
	s := strings.TrimSuffix(strings.ReplaceAll(raw, "_", ""), "n")
	v, ok := new(big.Int).SetString(s, 0)
	if !ok {
		return nil, fmt.Errorf("invalid bigint literal %q", raw)
	}
	return v, nil
}
