package compiler

import (
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/regex"
)

// parser converts a token stream from lexer into a ProgramAST.
type parser struct {
	lex *lexer
	// lexVal stores the parser's lexer inline to avoid a separate heap allocation.
	lexVal     lexer
	cur        token
	typescript bool
	syncModule bool
	inFunc     int
	// topAwait is one past the offset of the first await the top level
	// binds where await is the operator, or 0. A parse error after it is
	// reported there, as psychoscript reports its first module error.
	topAwait uint32
	// awaitRef is one past the offset of the token after the first await
	// read as a name where await is the operator, or 0: oxc's parse fails
	// at that token, so no later error is reached.
	awaitRef uint32
	// escAwait tracks the top level's escaped awaits; see escaped-await.go.
	escAwait escAwaitState
	// using is where the next statement stands, which decides how a using
	// declaration there is refused. Each caller of parseStmt sets it.
	using usingPlace
	// staticBlock marks a class static block's body, outside any function
	// in it, where return is refused.
	staticBlock bool
	inAsync     int
	// yield marks oxc's Yield context, where yield is the operator: a
	// generator's parameters and body, and an arrow's parameters inside
	// one. An arrow body, a class field initializer and a static block
	// leave it.
	yield    bool
	inLoop   int
	inSwitch int
	inClass  int
	privates []privateScope
	// tsMembers collects the innermost TypeScript class body's elements
	// for classTSError.
	tsMembers []tsMember
	// privateDup is the first repeated private name, which the reference
	// reports only after every other parse and semantic error.
	privateDup *CompileError
	// newTarget allows new.target: in a non-arrow function's parameters and
	// body, a class field initializer or a static block, and in an arrow
	// inside one, as oxc's NewTarget context does.
	newTarget bool
	// recoverable is the first error oxc's parser records and parses past,
	// such as as or satisfies in JavaScript. Every parser error after it
	// reports it instead; a lexical error still comes first.
	recoverable *CompileError
	inAmbient   int
	// inNamespace counts the non-ambient namespace bodies being parsed. A
	// nested namespace holding a runtime value leaves the error to the
	// outermost one, where the reference reports it.
	inNamespace int
	depth       uint32
	// decoratorAt is the first decorator's offset in JavaScript, which
	// psychoscript refuses only once the whole program parses.
	decoratorAt *uint32
	// exportAt is the first export's offset in the program body, which
	// psychoscript refuses only once the whole program parses.
	exportAt *uint32
	// exportNames maps each name the program exports to its first offset;
	// exportErr is the first repeated one, refused after the parse.
	exportNames map[string]uint32
	exportErr   *CompileError
	// topLevel marks the next statement as one in the program body.
	topLevel bool
	// decoratorLHS marks the next left-hand side read as a decorator's,
	// which takes no computed member.
	decoratorLHS bool
	// prevEnd is the end of the last token consumed.
	prevEnd uint32
	err     *CompileError
	// strict reports that the code being read is strict mode code.
	strict bool
	// legacySeen records that a legacy octal literal was read since the
	// current directive prologue began, and legacyTok the first one.
	legacySeen bool
	legacyTok  token
	// semanticErr is the first error the parser finds that oxc reports in
	// its semantic pass: a strict mode legacy literal, a lexical binding
	// named let or a using declaration at the script's top level. Every
	// parse error comes first. semanticKey orders it against the semantic
	// errors later passes find: oxc checks a node when it leaves it, so an
	// error on a node is keyed by the node's end and comes after the
	// errors inside it.
	semanticErr *CompileError
	semanticKey uint32
	// lexErr is the lexer error p.err took, if it took one, and lexFate
	// how oxc's parser fails after it.
	lexErr  *CompileError
	lexFate lexFate
	// moduleCode records an import or export declaration outside the
	// program body in JavaScript, which oxc reports as an error the
	// reference accepts; it still makes a Flow program fail.
	moduleCode bool
	// labelFunc reports that a function declaration may be the body of a
	// label the next statement starts; parseStmt resets it.
	labelFunc bool
	// definite marks the recorded error as one no other reading avoids.
	definite bool
	// arrowTries counts the arrow parameter lists being read on trial, and
	// notArrows holds the trials that failed inside another one. The rewound
	// text is read again, so without the record each level of nesting would
	// double the work.
	arrowTries int
	notArrows  map[arrowTrial]struct{}
	// esm enables ES module compilation with top-level export declarations.
	esm bool
	// cancel stops the parse once the compile's context ends.
	cancel *cancelCheck
	// arena slab-allocates AST nodes and child slices for this parse.
	arena *astArena
	// stmtScratch and exprScratch are reusable LIFO scratch stacks for
	// block statement lists and array literals.
	stmtScratch []Stmt
	exprScratch []Expr
}

// arrowTrial is a parenthesis read as the start of an arrow's parameters, and
// the context that decides how the text in it reads.
type arrowTrial struct {
	at                                  uint32
	strict, yield, newTarget, fn, async bool
}

type parserState struct {
	pos       int
	cur       token
	err       *CompileError
	recovered *CompileError
	// recoverable is the parser's recoverable error, which a rewound
	// parse drops.
	recoverable *CompileError
	lexFate     lexFate
	topAwait    uint32
	awaitRef    uint32
	newTarget   bool
	yield       bool
}

// parserPool reuses parser structs and their small/medium AST slab tails
// across compiles so multi-module ESM graphs avoid per-module arena churn.
var parserPool = sync.Pool{New: func() any {
	// Allocate one parser and its reusable AST arena together.
	return &parser{arena: new(astArena)}
}}

// newParserPooled acquires a recycled parser initialized for src; callers must
// pair it with releaseParser once the AST is no longer referenced.
func newParserPooled(src string, typescript, syncModule, esm bool) *parser {
	// Acquire a pooled parser while keeping its retained arena and scratch slices.
	p := parserPool.Get().(*parser)
	arena := p.arena
	stmtScratch := p.stmtScratch
	exprScratch := p.exprScratch
	*p = parser{
		typescript:  typescript,
		syncModule:  syncModule,
		esm:         esm,
		labelFunc:   true,
		arena:       arena,
		stmtScratch: stmtScratch,
		exprScratch: exprScratch,
	}

	// Size statement scratch and prime the inline lexer on src.
	if len(src) >= 256 {
		want := min(max(16, len(src)/128), 256)
		if cap(p.stmtScratch) < want {
			p.stmtScratch = make([]Stmt, 0, want)
		}
	}
	p.lexVal.init(src)
	p.lex = &p.lexVal
	p.arena.init(len(src))
	p.next()
	return p
}

// releaseParser clears transient references and AST slabs on p and returns it
// to parserPool.
func releaseParser(p *parser) {
	// Reset arena slabs and clear scratch slices, dropping oversized buffers.
	if p == nil {
		return
	}
	p.arena.reset()
	clear(p.stmtScratch)
	if cap(p.stmtScratch) > 256 {
		p.stmtScratch = nil
	} else {
		p.stmtScratch = p.stmtScratch[:0]
	}
	clear(p.exprScratch)
	if cap(p.exprScratch) > 256 {
		p.exprScratch = nil
	} else {
		p.exprScratch = p.exprScratch[:0]
	}

	// Zero all transient parser fields while keeping retained arena and scratch.
	arena := p.arena
	stmtScratch := p.stmtScratch
	exprScratch := p.exprScratch
	*p = parser{
		arena:       arena,
		stmtScratch: stmtScratch,
		exprScratch: exprScratch,
	}
	parserPool.Put(p)
}

func newParser(src string, typescript, syncModule, esm bool) *parser {
	// Initialize the inline lexer and pre-size statement scratch for small files.
	p := &parser{
		typescript:  typescript,
		syncModule:  syncModule,
		esm:         esm,
		labelFunc:   true,
		arena:       new(astArena),
		stmtScratch: nil,
	}
	if len(src) >= 256 {
		p.stmtScratch = make([]Stmt, 0, min(max(16, len(src)/128), 256))
	}
	p.lexVal.init(src)
	p.lex = &p.lexVal
	p.arena.init(len(src))
	p.next()
	return p
}

func (p *parser) save() parserState {
	return parserState{
		pos: p.lex.pos, cur: p.cur, err: p.err, recovered: p.lex.recovered, recoverable: p.recoverable, lexFate: p.lexFate,
		topAwait: p.topAwait, awaitRef: p.awaitRef, newTarget: p.newTarget, yield: p.yield,
	}
}

func (p *parser) restore(st parserState) {
	// Rewind lexer position and lookahead token to saved checkpoint.
	p.lex.pos = st.pos
	p.lex.err, p.lex.recovered = nil, st.recovered
	p.cur = st.cur

	// Drop the errors and notes the rewound tokens made.
	p.err = st.err
	p.recoverable = st.recoverable
	p.lexFate = st.lexFate
	p.topAwait, p.awaitRef = st.topAwait, st.awaitRef
	p.newTarget = st.newTarget
	p.yield = st.yield
	p.definite = false
}

// next consumes the current token as what it is. A keyword spelled with a
// Unicode escape is refused, as oxc refuses it wherever it reads the keyword;
// a position that reads any word as a name uses advance.
func (p *parser) next() token {
	if p.escapedKeyword() {
		p.failEscapedKeyword()
	}
	return p.advance()
}

func (p *parser) advance() token {
	// Advance to the next token and propagate any lexer error.
	p.cancel.step()
	prev := p.cur
	p.prevEnd = prev.end
	p.cur = p.lex.nextToken()
	if p.lex.err != nil && p.err == nil {
		p.err, p.lexErr = p.lex.err, p.lex.err
	}

	// Strict code has no legacy octal literal.
	if prev.legacy {
		if !p.legacySeen {
			p.legacyTok = prev
		}
		p.legacySeen = true
		if p.strict {
			p.failLegacy(prev)
		}
	}
	return prev
}

// failLegacy records the strict mode error for legacy token tok as acorn
// words it, after any parse error: a legacy number is invalid, or a
// decimal with a leading zero when it is not octal; a string
// with \8 or \9 first has a bad escape, placed as oxc labels it two past
// the quote; any other legacy string is an octal literal at its first
// backslash.
func (p *parser) failLegacy(tok token) {
	switch {
	case tok.kind != tokString && strings.ContainsAny(p.lex.src[tok.start:tok.end], "89.eE"):
		p.failSemantic("Decimals with leading zeros are not allowed in strict mode", tok.start)
	case tok.kind != tokString:
		p.failSemantic("Invalid number", tok.start)
	case tok.legacyDigit:
		p.failSemantic("Bad character escape sequence", tok.start+2)
	default:
		at := tok.start
		if i := strings.IndexByte(p.lex.src[tok.start:tok.end], '\\'); i >= 0 {
			at += uint32(i)
		}
		p.failSemantic("Octal literal in strict mode", at)
	}
}

// letBindingMessage is the error for a let binding in a lexical
// declaration that keyword starts: acorn's wording for let, oxc's for the
// others.
func letBindingMessage(keyword string) string {
	if keyword == "let" {
		return "let is disallowed as a lexically bound name"
	}
	return "`let` cannot be declared as a variable name inside of a `" + keyword + "` declaration"
}

// failSemantic records the first error oxc reports in its semantic pass,
// at offset at; the parse goes on.
func (p *parser) failSemantic(msg string, at uint32) {
	p.failSemanticLeave(msg, at, at)
}

// failSemanticLeave records a semantic error, at offset at, on a node that
// ends at end, which keys its order; the smallest key is kept, the first
// of equal keys.
func (p *parser) failSemanticLeave(msg string, at, end uint32) {
	if p.semanticErr == nil || end < p.semanticKey {
		p.semanticErr = parseErrorAt(msg, at)
		p.semanticKey = end
	}
}

// semanticFirst returns whichever of err, a semantic error a later pass
// found, and the parser's semantic error oxc reports first.
func (p *parser) semanticFirst(err *CompileError) *CompileError {
	if p.semanticErr != nil && (err.Offset == nil || p.semanticKey < *err.Offset) {
		return p.semanticErr
	}
	return err
}

// arrowTrialErr marks a failed speculative arrow parameter parse without
// allocating an error message that restore immediately discards.
var arrowTrialErr = CompileError{Kind: DiagnosticParseError}

// fail records the first parse error at byte offset at, naming the token a generic "Unexpected token" means.
func (p *parser) fail(msg string, at uint32) {
	if p.err == nil {
		if p.arrowTries > 0 {
			p.err = &arrowTrialErr
		} else {
			if msg == "Unexpected token" {
				msg = unexpectedToken(p.lex.src, at)
			}
			p.err = parseErrorAt(msg, at)
		}
	}
	if p.err == p.lexErr && p.lexFate == lexUnfailed {
		p.lexFate = lexFailed
	}
}

// enterFunction enters a non-arrow function's parameters and body, where
// new.target is allowed and yield is the operator if the function is a
// generator, and returns what restores the outer context.
func (p *parser) enterFunction(isGen bool) func() {
	outerNewTarget, outerYield := p.newTarget, p.yield
	p.newTarget, p.yield = true, isGen
	return func() { p.newTarget, p.yield = outerNewTarget, outerYield }
}

// recoverAt records err as the first recoverable error unless one is set.
func (p *parser) recoverAt(err *CompileError) {
	if p.recoverable == nil {
		p.recoverable = err
	}
}

// jsTSAssertionError is the reference's error for an as or satisfies
// expression in JavaScript whose operand starts at at: satisfies is named,
// and as, when satisfies is false, is an unexpected token after the
// operand's first word.
func jsTSAssertionError(src string, satisfies bool, at uint32) *CompileError {
	// satisfies is named at the operand.
	if satisfies {
		return parseErrorAt("Type satisfaction expressions can only be used in TypeScript files", at)
	}

	// as stands at the token after the operand's first word.
	end := int(at)
	for end < len(src) {
		r, size := utf8.DecodeRuneInString(src[end:])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '$' {
			break
		}
		end += size
	}
	next := nextTokenStart(src, uint32(end))
	return parseErrorAt(unexpectedToken(src, next), next)
}

// failDefinite records an error no other reading of the source avoids, so a
// speculative parse, such as an arrow's parameters, keeps it.
func (p *parser) failDefinite(msg string, at uint32) {
	if p.err == nil || p.err == &arrowTrialErr {
		if msg == "Unexpected token" {
			msg = unexpectedToken(p.lex.src, at)
		}
		p.err = parseErrorAt(msg, at)
	}
	if p.err == p.lexErr && p.lexFate == lexUnfailed {
		p.lexFate = lexFailed
	}
	p.definite = true
}

// failRestComma records a comma after a rest element at restAt, the current
// token: a trailing one before closer, or one before more elements, as acorn
// words them. Only a parameter list's rest is definite: a bracketed pattern
// that fails here may still read as an array or object literal.
func (p *parser) failRestComma(notLast string, restAt uint32, closer tokenKind) {
	// Only a parameter list is certainly a pattern, so only it fails
	// definitely.
	fail := p.fail
	if closer == tokRParen {
		fail = p.failDefinite
	}

	// A comma right before the closer is a trailing comma; otherwise the
	// rest is followed by more elements.
	comma := p.cur.start
	next := nextTokenStart(p.lex.src, p.cur.end)
	if int(next) < len(p.lex.src) && p.lex.src[next] == closerByte(closer) {
		fail("Comma is not permitted after the rest element", comma)
		return
	}
	fail(notLast, restAt)
}

// closerByte is the source byte of a closing bracket token.
func closerByte(k tokenKind) byte {
	switch k {
	case tokRParen:
		return ')'
	case tokRBracket:
		return ']'
	}
	return '}'
}

func (p *parser) failUnsupported(msg string, at uint32) {
	if p.err == nil {
		off := at
		p.err = &CompileError{
			Kind:    DiagnosticUnsupportedSyntax,
			Message: msg,
			Offset:  &off,
		}
	}
}

func (p *parser) enter() bool {
	// Bound the parser's own recursion. psychoscript's nesting limit is a
	// count over the finished tree (checkDepth), where parentheses do not
	// count, so this backstop sits far above it and only stops a program
	// too deep to compile at all, with the run layer's unplaced error.
	p.depth++
	if p.depth > maxParseRecursion {
		if p.err == nil {
			p.err = &CompileError{
				Kind:    DiagnosticParseError,
				Message: "SyntaxError: Program is nested too deeply to compile.",
			}
			p.definite = true
		}
		return false
	}
	return true
}

func (p *parser) leave() {
	if p.depth > 0 {
		p.depth--
	}
}

func (p *parser) expect(k tokenKind) token {
	// Consume expected token kind or record a syntax error.
	if p.cur.kind != k {
		p.fail("Unexpected token", p.cur.start)
		return p.cur
	}
	return p.next()
}

// escapedKeyword reports whether the current token is a keyword spelled with
// a Unicode escape. It may name a property; next refuses it anywhere else.
func (p *parser) escapedKeyword() bool {
	return p.cur.escaped && p.cur.kind >= tokBreak
}

// escapedWord reports whether the current token is word spelled with an escape.
func (p *parser) escapedWord(word string) bool {
	return p.cur.kind == tokIdent && p.cur.escaped && p.cur.text == word
}

// failEscapedKeyword refuses a keyword spelled with an escape where oxc
// reads it as that keyword.
func (p *parser) failEscapedKeyword() {
	p.fail(escapedKeywordMessage, p.cur.start)
}

// escapedKeywordKey refuses a shorthand property whose key is a keyword
// spelled with an escape: it names a property but cannot stand alone, and
// oxc names the token after it.
func (p *parser) escapedKeywordKey(name string, key Span) bool {
	if _, kw := lookupKeyword(name); !kw || !strings.Contains(p.lex.src[key.Start:key.End], "\\") {
		return false
	}
	p.fail(unexpectedToken(p.lex.src, p.cur.start), p.cur.start)
	return true
}

// peekKind returns the kind of the token after the current one.
func (p *parser) peekKind() tokenKind {
	// Lex one token ahead without the keyword check, then rewind.
	st := p.save()
	p.advance()
	k := p.cur.kind
	p.restore(st)
	return k
}

// contextualKeyword reports word where it can only be the keyword, refusing
// it when spelled with an escape.
func (p *parser) contextualKeyword(word string) bool {
	if p.escapedWord(word) {
		p.failEscapedKeyword()
		return true
	}
	return p.isContextual(word)
}

func (p *parser) isContextual(word string) bool {
	return p.cur.kind == tokIdent && !p.cur.escaped && p.cur.text == word
}

func (p *parser) consumeSemi() {
	// Consume an explicit semicolon or apply Automatic Semicolon Insertion.
	if p.cur.kind == tokSemi {
		p.next()
		return
	}
	if p.cur.kind == tokEOF || p.cur.kind == tokRBrace || p.cur.lineBefore {
		return
	}
	p.fail("Unexpected token", p.cur.start)
}

func (p *parser) allowAwaitOp() bool {
	if p.inFunc > 0 {
		return p.inAsync > 0
	}
	return !p.syncModule
}

// parseProgram parses the full source into a ProgramAST.
func (p *parser) parseProgram() (*ProgramAST, *CompileError) {
	// Parse top-level statements until EOF or first error.
	start := p.cur.start
	body, _ := p.parseStmtList(tokEOF, true)
	if p.recoverable != nil && (p.err == nil || p.err != p.lexErr || p.lexFate == lexPopped) {
		return nil, p.recoverable
	}
	if p.err != nil {
		return nil, p.err
	}
	return &ProgramAST{
		Sp:         Span{Start: start, End: p.cur.end},
		Body:       body,
		TypeScript: p.typescript,
		ESM:        p.esm,
		PrivateDup: p.privateDup,
	}, nil
}

// parseStmt parses a single statement or declaration.
func (p *parser) parseStmt() Stmt {
	// Enforce nesting depth, reject decorators, handle TS statements, and dispatch JS statements.
	if !p.enter() {
		return nil
	}
	defer p.leave()
	labelFunc := p.labelFunc
	p.labelFunc = true
	top := p.topLevel
	p.topLevel = false

	// Read decorators before a class or export in JS mode, refused once the
	// program parses; TS mode reports them as unsupported syntax at once.
	if p.cur.kind == tokAt {
		if p.typescript {
			p.failUnsupported("SyntaxError: Decorators are not supported.", p.cur.start)
			return nil
		}
		if !p.parseDecorators() || (p.cur.kind != tokClass && p.cur.kind != tokExport) {
			p.fail("Unexpected token", p.cur.start)
			return nil
		}
	}

	// Handle TypeScript-specific statement forms when enabled.
	if p.typescript {
		if st, handled := p.tryParseTSStmt(); handled {
			return st
		}
	}

	// Dispatch statement keywords.
	switch p.cur.kind {
	case tokSemi:
		tok := p.next()
		return p.arena.emptyStmt(EmptyStmt{Sp: Span{Start: tok.start, End: tok.end}})
	case tokLBrace:
		return p.parseBlock()
	case tokVar, tokConst:
		return p.parseVarDecl(false)
	case tokFunction:
		return p.parseFuncDecl(false, false)
	case tokClass:
		return p.parseClassDecl(p.inAmbient > 0, false)
	case tokIf:
		return p.parseIf()
	case tokWhile:
		return p.parseWhile()
	case tokDo:
		return p.parseDoWhile()
	case tokFor:
		return p.parseFor()
	case tokReturn:
		return p.parseReturn()
	case tokThrow:
		return p.parseThrow()
	case tokBreak:
		return p.parseBreak()
	case tokContinue:
		return p.parseContinue()
	case tokSwitch:
		return p.parseSwitch()
	case tokTry:
		return p.parseTry()
	case tokDebugger:
		tok := p.next()
		p.consumeSemi()
		return &DebuggerStmt{Sp: Span{Start: tok.start, End: tok.end}}
	case tokWith:
		return p.parseWith()
	case tokImport:
		return p.parseImportStmt(top)
	case tokExport:
		return p.parseExportStmt(top)
	}

	// Handle contextual 'let' declaration.
	if p.isContextual("let") && p.looksLikeLetDecl() {
		return p.parseVarDecl(false)
	}

	// Handle a using or await using declaration where one may stand.
	if p.looksLikeUsingDecl(false) {
		switch p.using {
		case usingScriptTop:
			// oxc's semantic pass refuses it as it leaves the declaration.
			at := p.cur.start
			d := p.parseVarDecl(false)
			if d != nil {
				p.failSemanticLeave(usingRefused, at, d.Span().End)
			}
			return d
		case usingNested:
			// oxc's parser refuses it after the declaration.
			at := p.cur.start
			d := p.parseVarDecl(false)
			p.refuseAfter(parseErrorAt(usingRefused, at))
			return d
		}
		return p.parseVarDecl(false)
	}

	// Handle contextual 'async function'.
	if p.isContextual("async") {
		st := p.save()
		p.next()
		if p.cur.kind == tokFunction && !p.cur.lineBefore {
			// The function's text starts at async.
			fd := p.parseFuncDecl(true, false)
			if fd == nil {
				return nil
			}
			fd.Sp.Start = st.cur.start
			return fd
		}
		p.restore(st)
	}

	// Handle labeled statements (ident : stmt).
	if p.cur.kind == tokIdent {
		st := p.save()
		lbl := p.next()
		if p.cur.kind == tokColon {
			p.checkIdentRef(lbl.text, lbl.start)
			if lbl.escaped && lbl.text == "await" && p.inFunc > 0 && p.allowAwaitOp() {
				p.fail(escapedKeywordMessage, lbl.start)
				return nil
			}
			if lbl.escaped && lbl.text == "await" {
				p.noteEscapedAwait(lbl.start)
			}
			p.next()
			body := p.parseSubStmt(labelFunc, labelFunc)
			if p.err != nil {
				return nil
			}
			return &LabeledStmt{
				Sp:    Span{Start: lbl.start, End: body.Span().End},
				Label: lbl.text,
				Body:  body,
			}
		}
		p.restore(st)
	}

	// Fallback: expression statement.
	expr := p.parseExpr(true)
	if p.err != nil {
		return nil
	}
	p.consumeSemi()
	return p.arena.exprStmt(ExprStmt{Sp: expr.Span(), Expr: expr})
}

func (p *parser) looksLikeLetDecl() bool {
	// Peek past 'let' to distinguish a declaration from an identifier
	// expression: a binding may follow on the next line, as no semicolon
	// is inserted where the declaration continues.
	st := p.save()
	p.next()
	next := p.cur
	p.restore(st)
	switch {
	case next.kind == tokIdent || next.kind == tokLBrace || next.kind == tokLBracket:
		return true
	case next.kind == tokIn || next.kind == tokInstanceOf:
		return false
	default:
		// oxc reads let then a keyword on the same line as a declaration
		// and refuses the keyword as its name.
		return next.kind >= tokBreak && !next.lineBefore
	}
}

// looksLikeUsingDecl reports whether a using declaration starts here:
// using, or await using where await is an operator, then a binding name,
// with no line break between them. In a for head, using of starts a for-of
// over the name using.
func (p *parser) looksLikeUsingDecl(inForHead bool) bool {
	// Look ahead from using or await using without consuming tokens.
	if !p.isContextual("using") && !(p.isContextual("await") && p.allowAwaitOp()) {
		return false
	}
	st := p.save()
	defer p.restore(st)
	if p.isContextual("await") {
		p.next()
		if !p.isContextual("using") || p.cur.lineBefore {
			return false
		}
	}
	p.next()
	return p.cur.kind == tokIdent && !p.cur.lineBefore && !(inForHead && p.isContextual("of"))
}

func (p *parser) parseBlock() *BlockStmt {
	// Parse '{' stmt* '}'.
	open := p.expect(tokLBrace)
	var buf [16]Stmt
	body := buf[:0]
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF && p.err == nil {
		p.using = usingFree
		st := p.parseStmt()
		if st != nil {
			body = append(body, st)
		}
	}
	closeTok := p.expect(tokRBrace)
	return p.arena.blockStmt(BlockStmt{Sp: Span{Start: open.start, End: closeTok.end}, Body: p.arena.copyStmts(body)})
}

func (p *parser) parseImportStmt(top bool) Stmt {
	// Handle import() expression vs unsupported import declarations.
	start := p.cur.start
	st := p.save()
	p.next()
	if p.cur.kind == tokLParen || p.cur.kind == tokDot {
		p.restore(st)
		expr := p.parseExpr(true)
		if p.err != nil {
			return nil
		}
		p.consumeSemi()
		return &ExprStmt{Sp: expr.Span(), Expr: expr}
	}
	p.noteModuleCode(top)
	if p.typescript && p.isContextual("type") {
		p.skipToStmtEnd()
		return &EmptyStmt{Sp: Span{Start: start, End: p.cur.start}, Erased: true}
	}
	if p.typescript && p.cur.kind == tokIdent {
		p.next()
		if p.cur.kind == tokAssign {
			if p.inAmbient == 0 {
				p.failUnsupported("SyntaxError: TypeScript 'import =' declarations are not supported.", start)
				return nil
			}
			p.skipToStmtEnd()
			return &EmptyStmt{Sp: Span{Start: start, End: p.cur.start}, Erased: true}
		}
	}
	return p.parseImportDecl(start)
}

// parseImportDecl parses an import declaration after its import keyword:
// a bare specifier, or a default binding, a namespace binding and a brace
// list of named bindings, then from and the specifier. A with clause after
// the specifier is read and ignored.
func (p *parser) parseImportDecl(start uint32) Stmt {
	// Read a phase and collect import specifiers in a stack buffer before arena-copying.
	decl := p.arena.importDecl(ImportDecl{})
	form := p.parseImportPhase()
	decl.Phase = form == importPhased || form == importSourceDefault
	var specBuf [8]ImportSpec
	specs := specBuf[:0]

	// Read the bindings. A source phase's default binding is its only one.
	if p.cur.kind != tokString {
		if p.cur.kind == tokIdent {
			specs = append(specs, p.importSpec(ImportSpecDefault, "", p.cur.start))
			if form == importDropFrom {
				p.next()
			}
			if p.cur.kind == tokComma && form != importSourceDefault {
				p.next()
			} else if !p.contextualKeyword("from") {
				p.fail("Unexpected token", p.cur.start)
			}
		}
		if p.err == nil && p.cur.kind == tokStar {
			at := p.next().start
			if !p.contextualKeyword("as") {
				p.fail("Unexpected token", p.cur.start)
				return nil
			}
			p.next()
			specs = append(specs, p.importSpec(ImportSpecNamespace, "", at))
		} else if p.err == nil && p.cur.kind == tokLBrace {
			// In TypeScript a list of only type-only names imports
			// nothing, so its declaration is erased.
			before := len(specs)
			var typeOnly int
			specs, typeOnly = p.parseNamedImports(specs)
			if p.err == nil && before == 0 && typeOnly > 0 && len(specs) == 0 {
				p.skipToStmtEnd()
				return p.arena.emptyStmt(EmptyStmt{Sp: Span{Start: start, End: p.cur.start}, Erased: true})
			}
		}
		if p.err != nil {
			return nil
		}
		if !p.contextualKeyword("from") {
			p.fail("Unexpected token", p.cur.start)
			return nil
		}
		p.next()
	}

	// Read the specifier and an ignored with clause.
	if p.cur.kind != tokString {
		p.fail("Unexpected token", p.cur.start)
		return nil
	}
	src := p.next()
	decl.Source = src.text
	if p.cur.kind == tokWith && !p.cur.lineBefore {
		p.next()
		p.parseObjectLiteral()
	}

	// End the declaration at its semicolon.
	end := p.cur.start
	p.consumeSemi()
	if p.err != nil {
		return nil
	}
	decl.Specs = p.arena.copyImportSpecs(specs)
	decl.Sp = Span{Start: start, End: end}
	return decl
}

// importForm is what parseImportPhase finds before an import declaration's
// bindings.
type importForm uint8

const (
	// importPlain is a declaration without a phase.
	importPlain importForm = iota
	// importPhased is an import defer or import source declaration.
	importPhased
	// importSourceDefault is an import source declaration whose single
	// default binding and from come next.
	importSourceDefault
	// importDropFrom is import source from followed by neither from nor the
	// specifier: oxc takes source as the default binding and drops the from.
	importDropFrom
)

// parseImportPhase reads the defer or source word that starts an import
// declaration's bindings as oxc does (oxc_parser js/module.rs 149-222):
// defer before a namespace binding, source before a single default binding.
// defer before a brace list or a default binding and source before any other
// binding are recoverable errors at the word, as is a phase word spelled with
// an escape. Otherwise the word is the default binding.
func (p *parser) parseImportPhase() importForm {
	// Look at the word and the two tokens after it.
	word := p.cur
	if word.kind != tokIdent || word.text != "defer" && word.text != "source" {
		return importPlain
	}
	st := p.save()
	p.advance()
	next := p.cur
	p.advance()
	third := p.cur
	p.restore(st)

	// Classify the word by what follows it.
	nextFrom := next.kind == tokIdent && next.text == "from"
	form := importPhased
	switch {
	case word.text == "defer" && next.kind == tokStar:
	case word.text == "defer" && next.kind == tokLBrace:
		p.recoverAt(parseErrorAt("Named imports are not allowed in a deferred import", word.start))
	case word.text == "defer" && next.kind == tokIdent && !nextFrom && next.text != "as":
		p.recoverAt(parseErrorAt("Default imports are not allowed in a deferred import", word.start))
	case word.text == "source" && nextFrom && third.kind == tokIdent && third.text == "from":
		form = importSourceDefault
	case word.text == "source" && nextFrom && third.kind != tokString:
		return importDropFrom
	case word.text == "source" && next.kind == tokIdent && !nextFrom:
		form = importSourceDefault
	case word.text == "source" && (next.kind == tokStar || next.kind == tokLBrace):
		p.recoverAt(parseErrorAt("Only a single default import is allowed in a source phase import", word.start))
	default:
		return importPlain
	}

	// Refuse a phase word spelled with an escape, and step past it.
	if word.escaped {
		p.recoverAt(parseErrorAt(escapedKeywordMessage, word.start))
	}
	p.next()
	return form
}

// parseNamedImports parses a brace list of named imports, each an export
// name, which may be a string or a reserved word when an as binding
// follows, appending them to specs. In TypeScript a name after a type
// modifier imports only a type: it is read, left out of specs and counted
// in typeOnly.
func (p *parser) parseNamedImports(specs []ImportSpec) (_ []ImportSpec, typeOnly int) {
	p.expect(tokLBrace)
	for p.err == nil && p.cur.kind != tokRBrace {
		erased := p.typeModifier()
		if erased {
			p.next()
			typeOnly++
		}
		kept := len(specs)
		at := p.cur.start
		name := p.cur
		switch {
		case name.kind == tokString:
			p.next()
		case name.kind == tokIdent || name.kind >= tokBreak:
			p.advance()
		default:
			p.fail("Unexpected token", at)
			return nil, 0
		}
		if p.contextualKeyword("as") {
			p.next()
			specs = append(specs, p.importSpec(ImportSpecNamed, name.text, at))
		} else if name.kind == tokIdent {
			specs = append(specs, ImportSpec{Sp: Span{Start: at, End: name.end}, Kind: ImportSpecNamed,
				Imported: name.text, Local: p.arena.identPattern(IdentPattern{Sp: Span{Start: name.start, End: name.end}, Name: name.text})})
		} else {
			p.fail("Unexpected token", p.cur.start)
			return nil, 0
		}
		if erased {
			specs = specs[:kept]
		}
		if p.cur.kind != tokRBrace {
			p.expect(tokComma)
		}
	}
	p.expect(tokRBrace)
	return specs, typeOnly
}

// typeModifier reports whether the current word is TypeScript's type
// modifier on an import or export list entry: type followed by the name it
// marks, not by the end of the entry or an as rename of a name type.
func (p *parser) typeModifier() bool {
	// Only TypeScript marks list entries as types.
	if !p.typescript || !p.isContextual("type") {
		return false
	}

	// Peek at the next token and rewind.
	st := p.save()
	p.advance()
	k := p.cur.kind
	ok := k != tokComma && k != tokRBrace && k != tokEOF && !p.isContextual("as")
	p.restore(st)
	return ok
}

// importSpec reads the binding name of a specifier of kind starting at at.
func (p *parser) importSpec(kind ImportSpecKind, imported string, at uint32) ImportSpec {
	tok := p.expectIdentName()
	return ImportSpec{Sp: Span{Start: at, End: tok.end}, Kind: kind, Imported: imported,
		Local: p.arena.identPattern(IdentPattern{Sp: Span{Start: tok.start, End: tok.end}, Name: tok.text})}
}

func (p *parser) parseExportStmt(top bool) Stmt {
	// Handle TypeScript 'export =' and type-only exports, otherwise reject runtime export.
	start := p.cur.start
	p.noteModuleCode(top)
	p.next()
	if p.typescript && p.cur.kind == tokAssign {
		if p.inAmbient == 0 {
			p.failUnsupported("SyntaxError: TypeScript 'export =' declarations are not supported.", start)
			return nil
		}
		p.skipToStmtEnd()
		return &EmptyStmt{Sp: Span{Start: start, End: p.cur.start}, Erased: true}
	}

	// An exported import alias outside an ambient context is an import =
	// declaration, which psychoscript refuses at its import keyword.
	if p.typescript && p.inAmbient == 0 && p.cur.kind == tokImport && p.importEqualsNext() {
		p.failUnsupported("SyntaxError: TypeScript 'import =' declarations are not supported.", p.cur.start)
		return nil
	}

	// export type ... and a UMD global's export as namespace declare types
	// only.
	if p.typescript && (p.isContextual("type") || p.isContextual("as") && p.peekKind() == tokIdent) {
		p.skipToStmtEnd()
		return &EmptyStmt{Sp: Span{Start: start, End: p.cur.start}, Erased: true}
	}
	if p.inAmbient > 0 {
		return p.parseStmt()
	}

	// An exported TypeScript declaration with no runtime value, such as an
	// interface or a declare, exports nothing and is erased.
	if p.typescript {
		st := p.save()
		if d, ok := p.tryParseTSStmt(); ok {
			if p.err != nil {
				return nil
			}
			if e, erased := d.(*EmptyStmt); erased && e.Erased {
				e.Sp.Start = start
				return e
			}
		}
		p.restore(st)
	}

	// psychoscript parses the whole program before it refuses an export
	// in the program body, so read the export through and refuse it once
	// the program parses. One nested deeper parses and fails when it runs.
	// In ES module mode, top-level exports return their ExportDecl AST.
	decl, kind := p.parseExportBody(top)
	if p.err != nil {
		return nil
	}
	if kind == "" {
		// A TypeScript list of only type-only names exports nothing.
		return &EmptyStmt{Sp: Span{Start: start, End: p.prevEnd}, Erased: true}
	}
	if !top {
		return &UnsupportedStmt{Sp: Span{Start: start, End: p.prevEnd}, Kind: kind}
	}
	if p.esm && decl != nil {
		decl.Sp = Span{Start: start, End: p.prevEnd}
		return decl
	}
	if p.exportAt == nil {
		at := start
		p.exportAt = &at
	}
	return &EmptyStmt{Sp: Span{Start: start, End: p.prevEnd}, Erased: true}
}

// parseExportBody reads what follows export: a default export, a star or
// named re-export, a local name list, or a declaration. It returns the
// ExportDecl (when top && p.esm) and the statement's ESTree kind. In the
// program body it keeps the exported names, which may not repeat.
func (p *parser) parseExportBody(top bool) (*ExportDecl, string) {
	switch {
	case p.cur.kind == tokDefault:
		if top {
			p.exported("default", p.cur.start)
		}
		p.next()
		defDecl, defExpr := p.parseExportDefault()
		if p.esm && top {
			return p.arena.exportDecl(ExportDecl{Kind: ExportDeclDefault, Decl: defDecl, Expr: defExpr}), "ExportDefaultDeclaration"
		}
		return nil, "ExportDefaultDeclaration"
	case p.cur.kind == tokStar:
		p.next()
		var starAs string
		if p.contextualKeyword("as") {
			p.next()
			starAs = p.exportName(top)
		}
		src := p.exportFrom(true)
		if p.esm && top {
			return p.arena.exportDecl(ExportDecl{Kind: ExportDeclAll, StarAs: starAs, Source: src}), "ExportAllDeclaration"
		}
		return nil, "ExportAllDeclaration"
	case p.cur.kind == tokLBrace:
		specs, src, typeOnly := p.exportList(top)
		if typeOnly {
			return nil, ""
		}
		if p.esm && top {
			return p.arena.exportDecl(ExportDecl{Kind: ExportDeclNamed, Specs: specs, Source: src}), "ExportNamedDeclaration"
		}
	case p.cur.kind == tokVar, p.cur.kind == tokConst, p.isContextual("let"):
		decl := p.parseVarDecl(false)
		if top && decl != nil {
			for i := range decl.Decls {
				p.exportPattern(decl.Decls[i].ID)
			}
		}
		if p.esm && top && decl != nil {
			return p.arena.exportDecl(ExportDecl{Kind: ExportDeclNamed, Decl: decl}), "ExportNamedDeclaration"
		}
	case p.cur.kind == tokFunction, p.isContextual("async") && p.peekKind() == tokFunction:
		st := p.parseStmt()
		p.exportNamed(top, st)
		if p.esm && top && st != nil {
			return p.arena.exportDecl(ExportDecl{Kind: ExportDeclNamed, Decl: st}), "ExportNamedDeclaration"
		}
	case p.cur.kind == tokClass && (p.peekKind() == tokLBrace || p.peekKind() == tokExtends):
		// oxc reads a class with no name here and leaves it to be refused.
		p.parseClassExpr()
	case p.cur.kind == tokClass:
		st := p.parseStmt()
		p.exportNamed(top, st)
		if p.esm && top && st != nil {
			return p.arena.exportDecl(ExportDecl{Kind: ExportDeclNamed, Decl: st}), "ExportNamedDeclaration"
		}
	case p.typescript && p.isContextual("abstract") && p.peekKind() == tokClass:
		st := p.parseStmt()
		p.exportNamed(top, st)
		if p.esm && top && st != nil {
			return p.arena.exportDecl(ExportDecl{Kind: ExportDeclNamed, Decl: st}), "ExportNamedDeclaration"
		}
	case p.isContextual("using"):
		p.fail("Using declarations cannot be exported directly", p.cur.start)
	default:
		p.fail("Unexpected token", p.cur.start)
	}
	return nil, "ExportNamedDeclaration"
}

// exportList reads a braced export list and its from clause. Without from,
// each local name must be a binding: not a string or reserved word. It
// reports the parsed specs, optional from source, and whether the list is
// TypeScript type-only names only, which export nothing.
func (p *parser) exportList(top bool) (specs []ExportSpec, source string, typeOnly bool) {
	// Read each local name and its optional exported name, keeping the
	// first that could only be re-exported.
	p.next()
	var bad *token
	entries, types := 0, 0
	for p.err == nil && p.cur.kind != tokRBrace {
		entries++
		record := top
		isType := false
		if p.typeModifier() {
			p.next()
			types++
			record = false
			isType = true
		}
		local := p.cur
		if bad == nil && (local.kind == tokString || local.kind >= tokBreak) {
			bad = &local
		}
		localName := p.exportName(false)
		exportedName := localName
		endPos := local.end
		if p.contextualKeyword("as") {
			p.next()
			exportedTok := p.cur
			exportedName = p.exportName(record)
			endPos = exportedTok.end
		} else if record {
			p.exported(local.text, local.start)
		}
		if p.esm && top && !isType {
			specs = append(specs, ExportSpec{
				Sp:       Span{Start: local.start, End: endPos},
				Local:    localName,
				Exported: exportedName,
			})
		}
		if p.cur.kind != tokComma {
			break
		}
		p.next()
	}
	p.expect(tokRBrace)
	if p.err == nil && bad != nil && !p.isContextual("from") && !p.escapedWord("from") {
		what := "A reserved word"
		if bad.kind == tokString {
			what = "A string literal"
		}
		p.fail(what+" cannot be used as an exported binding without `from`", bad.start)
		return nil, "", false
	}
	source = p.exportFrom(false)
	if p.esm && top && source == "" {
		for i := range specs {
			specs[i].LocalIdent = &IdentExpr{Sp: specs[i].Sp, Name: specs[i].Local}
		}
	}
	return specs, source, entries > 0 && entries == types
}

// parseExportDefault reads a default export: a function or class, which
// needs no name and ends without a semicolon, or an expression.
func (p *parser) parseExportDefault() (Stmt, Expr) {
	switch {
	case p.cur.kind == tokFunction:
		fe := p.parseFuncExpr(false)
		if p.esm && fe != nil && fe.Name != "" {
			return &FuncDecl{
				Sp:        fe.Sp,
				Name:      fe.Name,
				NameSpan:  fe.Sp,
				Params:    fe.Params,
				Body:      fe.Body,
				Async:     fe.Async,
				Generator: fe.Generator,
			}, nil
		}
		return nil, fe
	case p.isContextual("async") && p.peekKind() == tokFunction:
		p.next()
		fe := p.parseFuncExpr(true)
		if p.esm && fe != nil && fe.Name != "" {
			return &FuncDecl{
				Sp:        fe.Sp,
				Name:      fe.Name,
				NameSpan:  fe.Sp,
				Params:    fe.Params,
				Body:      fe.Body,
				Async:     fe.Async,
				Generator: fe.Generator,
			}, nil
		}
		return nil, fe
	case p.cur.kind == tokClass:
		ce := p.parseClassExpr()
		if p.esm && ce != nil && ce.Name != "" {
			return &ClassDecl{
				Sp:       ce.Sp,
				Name:     ce.Name,
				NameSpan: ce.Sp,
				Super:    ce.Super,
				Members:  ce.Members,
			}, nil
		}
		return nil, ce
	default:
		e := p.parseAssignExpr(true)
		p.consumeSemi()
		return nil, e
	}
}

// exportName reads a name in an export list: a word or a string. With
// record set it is an exported name of the program.
func (p *parser) exportName(record bool) string {
	if p.cur.kind == tokString || p.cur.kind == tokIdent || p.cur.kind >= tokBreak {
		tok := p.advance()
		if record {
			p.exported(tok.text, tok.start)
		}
		return tok.text
	}
	p.fail("Unexpected token", p.cur.start)
	return ""
}

// exportNamed records the name an exported function or class declares.
func (p *parser) exportNamed(top bool, st Stmt) {
	// A failed parse may return a typed nil.
	if !top || p.err != nil {
		return
	}
	switch d := st.(type) {
	case *FuncDecl:
		p.exported(d.Name, d.NameSpan.Start)
	case *ClassDecl:
		p.exported(d.Name, d.NameSpan.Start)
	}
}

// exportPattern records each name an exported declaration binds.
func (p *parser) exportPattern(pat Pattern) {
	switch x := pat.(type) {
	case *IdentPattern:
		p.exported(x.Name, x.Sp.Start)
	case *ArrayPattern:
		for i := range x.Elems {
			p.exportPattern(x.Elems[i].Pattern)
		}
	case *ObjectPattern:
		for i := range x.Props {
			p.exportPattern(x.Props[i].Value)
		}
	}
}

// exported records an exported name of the program at at. oxc refuses a
// repeated name once the program parses, at its first export.
func (p *parser) exported(name string, at uint32) {
	// Keep the first offset of each name; a repeat sets the deferred error.
	if p.exportNames == nil {
		p.exportNames = map[string]uint32{}
	}
	first, dup := p.exportNames[name]
	if !dup {
		p.exportNames[name] = at
		return
	}
	if p.exportErr != nil {
		return
	}
	msg := "Duplicated export '" + name + "'"
	if name == "default" {
		msg = "A module cannot have multiple default exports"
	}
	p.exportErr = parseErrorAt(msg, first)
}

// exportFrom reads a re-export's from clause, required after a star, and
// the statement's end. Returns the module specifier if present.
func (p *parser) exportFrom(required bool) string {
	if p.err != nil {
		return ""
	}
	var src string
	if p.contextualKeyword("from") {
		p.next()
		if p.cur.kind != tokString {
			p.fail("Unexpected token", p.cur.start)
			return ""
		}
		src = p.cur.text
		p.next()
		if p.cur.kind == tokWith && !p.cur.lineBefore {
			p.next()
			p.parseObjectLiteral()
		}
	} else if required {
		p.fail("Unexpected token", p.cur.start)
		return ""
	}
	p.consumeSemi()
	return src
}

// tryParseTSStmt handles TypeScript declarations that are erased or rejected.
func (p *parser) tryParseTSStmt() (Stmt, bool) {
	// Attempt to parse TS type/interface/declare/enum/namespace/abstract declarations.
	start := p.cur.start

	// Handle 'type Name = ...' alias declarations.
	if p.isContextual("type") {
		st := p.save()
		p.next()
		if p.cur.kind == tokIdent && !p.cur.lineBefore {
			p.next()
			if p.cur.kind == tokLT {
				p.skipTypeArgsOrParams()
			}
			if p.cur.kind == tokAssign {
				p.next()
				p.skipTSType()
				p.consumeSemi()
				return &EmptyStmt{Sp: Span{Start: start, End: p.cur.start}, Erased: true}, true
			}
		}
		p.restore(st)
	}

	// Handle 'interface Name { ... }' declarations.
	if p.isContextual("interface") {
		st := p.save()
		p.next()
		if p.cur.kind == tokIdent && !p.cur.lineBefore {
			p.next()
			if p.cur.kind == tokLT {
				p.skipTypeArgsOrParams()
			}
			if p.cur.kind == tokExtends {
				p.next()
				for p.cur.kind != tokLBrace && p.cur.kind != tokEOF {
					p.next()
				}
			}
			if p.cur.kind == tokLBrace {
				p.skipBalanced(tokLBrace, tokRBrace)
				return &EmptyStmt{Sp: Span{Start: start, End: p.cur.start}, Erased: true}, true
			}
		}
		p.restore(st)
	}

	// Handle 'declare ...' ambient declarations.
	if p.isContextual("declare") && p.ambientDeclNext() {
		p.next()
		if p.inAmbient > 0 {
			p.fail("A 'declare' modifier cannot be used in an already ambient context.", start)
			return nil, true
		}
		p.inAmbient++
		d, _ := p.parseAmbientDecl(start)
		p.inAmbient--
		if d == nil {
			return nil, true
		}
		if e, ok := d.(*EmptyStmt); ok {
			e.Sp.Start = start
		}
		return d, true
	}

	// Handle 'const enum' and 'enum'.
	if p.cur.kind == tokConst {
		st := p.save()
		p.next()
		if p.isContextual("enum") && !p.cur.lineBefore {
			if p.inAmbient == 0 {
				p.failUnsupported("SyntaxError: TypeScript enums are not supported. Use a plain object instead.", start)
				return nil, true
			}
			p.skipToBlockOrSemi()
			return &EmptyStmt{Sp: Span{Start: start, End: p.cur.start}, Erased: true}, true
		}
		p.restore(st)
	}
	if p.isContextual("enum") {
		st := p.save()
		p.next()
		if p.cur.kind == tokIdent && !p.cur.lineBefore {
			if p.inAmbient == 0 {
				p.failUnsupported("SyntaxError: TypeScript enums are not supported. Use a plain object instead.", start)
				return nil, true
			}
			p.skipToBlockOrSemi()
			return &EmptyStmt{Sp: Span{Start: start, End: p.cur.start}, Erased: true}, true
		}
		p.restore(st)
	}

	// Handle 'namespace Foo { ... }' and 'module Foo { ... }'.
	if p.isContextual("namespace") || p.isContextual("module") {
		st := p.save()
		p.next()
		if !p.cur.lineBefore && (p.cur.kind == tokIdent || p.cur.kind == tokString) {
			d, _ := p.parseTSNamespace(start)
			return d, true
		}
		p.restore(st)
	}

	// Handle 'abstract class'.
	if p.isContextual("abstract") {
		st := p.save()
		p.next()
		if p.cur.kind == tokClass && !p.cur.lineBefore {
			return p.parseClassDecl(p.inAmbient > 0, true), true
		}
		p.restore(st)
	}

	return nil, false
}

// ambientDeclNext reports whether a declaration the declare keyword at the
// cursor may modify follows it on the same line.
func (p *parser) ambientDeclNext() bool {
	st := p.save()
	defer p.restore(st)
	p.next()
	return !p.cur.lineBefore && (p.cur.kind == tokVar || p.cur.kind == tokConst || p.cur.kind == tokFunction ||
		p.cur.kind == tokClass || p.isContextual("let") || p.isContextual("enum") ||
		p.isContextual("namespace") || p.isContextual("module") || p.isContextual("global") ||
		p.isContextual("type") || p.isContextual("interface") || p.isContextual("abstract") ||
		p.isContextual("async"))
}

// parseAmbientDecl parses the declaration after declare. A variable,
// function or class declaration parses in full, so its types meet the
// reference's checks, and its erased statement carries it for the
// analyzer's redeclaration checks; it compiles to nothing. It also reports
// whether the declaration is type-only in a namespace body, as the
// reference's is_type_only_namespace_declaration decides: a declared
// variable, function, class or plain enum is not.
func (p *parser) parseAmbientDecl(start uint32) (Stmt, bool) {
	// A global block's body is a scope of its own.
	if p.isContextual("global") {
		p.next()
		if p.cur.kind == tokLBrace {
			decls, typeOnly := p.parseAmbientBody(false)
			return p.ambientStmt(start, decls, true), typeOnly
		}
		return &EmptyStmt{Sp: Span{Start: start, End: p.cur.start}, Erased: true}, true
	}
	if p.isContextual("namespace") || p.isContextual("module") {
		st := p.save()
		p.next()
		if !p.cur.lineBefore && (p.cur.kind == tokIdent || p.cur.kind == tokString) {
			return p.parseTSNamespace(start)
		}
		p.restore(st)
	}

	// A const enum is a type; the other declarations are values.
	if p.cur.kind == tokVar || p.cur.kind == tokConst || p.cur.kind == tokFunction ||
		p.cur.kind == tokClass || p.isContextual("let") || p.isContextual("abstract") {
		typeOnly := p.constEnumNext()
		return p.ambientStmt(start, []Stmt{p.parseStmt()}, false), typeOnly
	}
	typeOnly := p.isContextual("type") || p.isContextual("interface")
	p.skipToBlockOrSemi()
	return &EmptyStmt{Sp: Span{Start: start, End: p.cur.start}, Erased: true}, typeOnly
}

// constEnumNext reports whether a const enum declaration starts at the
// cursor.
func (p *parser) constEnumNext() bool {
	// A const enum starts with const.
	if p.cur.kind != tokConst {
		return false
	}

	// Read ahead to the enum keyword, then rewind.
	st := p.save()
	defer p.restore(st)
	p.next()
	return p.isContextual("enum") && !p.cur.lineBefore
}

// ambientStmt is the erased statement standing for ambient declarations
// decls, which form a scope of their own when ns is set.
func (p *parser) ambientStmt(start uint32, decls []Stmt, ns bool) Stmt {
	if p.err != nil {
		return nil
	}
	return &EmptyStmt{Sp: Span{Start: start, End: p.cur.start}, Erased: true, Ambient: decls, AmbientScope: ns}
}

// nsRuntimeValues is the reference's error for a namespace or module
// declaration outside an ambient context that holds a runtime value.
const nsRuntimeValues = "SyntaxError: TypeScript namespaces with runtime values are not supported."

// parseTSNamespace parses a namespace or module declaration after its
// keyword and reports whether it holds only types, as the reference's
// namespace_body_is_type_only decides. Outside an ambient context such a
// declaration must hold only types: otherwise the outermost one fails at
// its start, and the parse stops at the first runtime member. psychoscript
// ignores oxc's own namespace body diagnostics, so an ambient body may
// import, re-export and assign its export.
func (p *parser) parseTSNamespace(start uint32) (Stmt, bool) {
	// A quoted module outside an ambient context is a runtime module.
	isStringMod := p.cur.kind == tokString
	if isStringMod && p.inAmbient == 0 {
		p.failNamespace(start)
		return nil, false
	}

	// Read the dotted name. A quoted module without a body declares no
	// types.
	p.next()
	for p.cur.kind == tokDot {
		p.next()
		p.expect(tokIdent)
	}
	if p.cur.kind != tokLBrace {
		p.consumeSemi()
		return &EmptyStmt{Sp: Span{Start: start, End: p.cur.start}, Erased: true}, !isStringMod
	}
	if p.inAmbient > 0 {
		decls, typeOnly := p.parseAmbientBody(!isStringMod)
		return p.ambientStmt(start, decls, true), typeOnly
	}

	// Parse the members while each is type-only.
	p.next() // skip '{'
	p.inNamespace++
	typeOnly := true
	for typeOnly && p.cur.kind != tokRBrace && p.cur.kind != tokEOF && p.err == nil {
		typeOnly = p.namespaceMember()
	}
	p.inNamespace--
	if !typeOnly {
		p.failNamespace(start)
		return nil, false
	}
	p.expect(tokRBrace)
	return &EmptyStmt{Sp: Span{Start: start, End: p.cur.start}, Erased: true}, true
}

// failNamespace fails the non-ambient namespace starting at start for its
// runtime value, unless an enclosing one reports it.
func (p *parser) failNamespace(start uint32) {
	if p.inNamespace == 0 {
		p.failUnsupported(nsRuntimeValues, start)
	}
}

// namespaceMember parses one member of a non-ambient namespace's body and
// reports whether it is type-only, as the reference's
// is_type_only_namespace_member decides: a type alias, interface, type
// import, nested namespace of types, or declared global block, module or
// const enum of types. An empty statement, a directive and every other
// export form are values. It stops at a runtime member.
func (p *parser) namespaceMember() bool {
	// An export modifies the declaration after it.
	if p.cur.kind == tokExport {
		p.next()
		if p.cur.kind == tokAssign || p.cur.kind == tokDefault || p.cur.kind == tokLBrace ||
			p.cur.kind == tokStar || p.cur.kind == tokImport || p.isContextual("as") {
			return false
		}
	}

	// Classify the declaration, parsing a nested body for its members.
	start := p.cur.start
	switch {
	case p.cur.kind == tokImport:
		if !p.typeImportNext() {
			return false
		}
		p.skipAmbientImport()
		return true
	case p.isContextual("declare") && p.ambientDeclNext():
		p.next()
		p.inAmbient++
		_, typeOnly := p.parseAmbientDecl(start)
		p.inAmbient--
		return typeOnly
	case p.isContextual("namespace") || p.isContextual("module"):
		st := p.save()
		p.next()
		if !p.cur.lineBefore && (p.cur.kind == tokIdent || p.cur.kind == tokString) {
			_, typeOnly := p.parseTSNamespace(start)
			return typeOnly
		}
		p.restore(st)
		return false
	case p.isContextual("type") || p.isContextual("interface"):
		_, ok := p.tryParseTSStmt()
		return ok
	}
	return false
}

// typeImportNext reports whether a type-only import declaration starts at
// the import keyword at the cursor: import type then a name list, a
// namespace import or a default name and from. A default import named
// type or a type-only import alias is not one.
func (p *parser) typeImportNext() bool {
	// Read ahead past import type, rewinding after.
	st := p.save()
	defer p.restore(st)
	p.next()
	if !p.isContextual("type") {
		return false
	}
	p.next()

	// A name list or namespace import is type-only; a name is when from
	// follows it.
	if p.cur.kind == tokLBrace || p.cur.kind == tokStar {
		return true
	}
	if p.cur.kind != tokIdent {
		return false
	}
	p.next()
	return p.isContextual("from")
}

// importAliasNext reports whether an import alias, optionally type-only,
// and its equals sign start at the cursor, which it leaves on the alias.
func (p *parser) importAliasNext() bool {
	if p.isContextual("type") && p.peekKind() == tokIdent {
		p.next()
	}
	return p.cur.kind == tokIdent && p.peekKind() == tokAssign
}

// skipRequire reads the external module reference require("m") at the
// cursor, which oxc parses in full: its parenthesized string is expected.
func (p *parser) skipRequire() {
	// Read require and the parenthesized string.
	p.next()
	p.expect(tokLParen)
	if p.err == nil && p.cur.kind != tokString {
		p.fail("Unexpected token", p.cur.start)
		return
	}
	p.next()
	p.expect(tokRParen)
}

// skipAmbientImport passes an import in an ambient body. An alias of a
// required module reads its reference, whose parse errors oxc reports.
func (p *parser) skipAmbientImport() {
	p.next()
	if p.importAliasNext() {
		p.next()
		p.next()
		if p.isContextual("require") {
			p.skipRequire()
		}
	}
	p.skipToStmtEnd()
}

// importEqualsNext reports whether an import = declaration's alias and
// equals sign follow the import keyword at the cursor.
func (p *parser) importEqualsNext() bool {
	st := p.save()
	defer p.restore(st)
	p.next()
	return p.importAliasNext()
}

// exportAssignWithOthers is the parse error for an export assignment in a
// quoted module that exports anything else.
const exportAssignWithOthers = "An export assignment cannot be used in a module with other exported elements."

// parseAmbientBody parses the braced body of an ambient namespace (ns set)
// or of a quoted module or global block, and returns the variable, function
// and class declarations it holds, a nested namespace as an erased
// statement carrying its own. A body holds declarations only; an export
// assignment shares a quoted module with no other export. It also reports
// whether every member is type-only, as the reference's
// module_block_is_type_only decides in an ambient context.
func (p *parser) parseAmbientBody(ns bool) ([]Stmt, bool) {
	// Track the export assignment and other exports a quoted module may
	// not hold together.
	p.next() // '{'
	var decls []Stmt
	assignAt, exported := uint32(0), false
	assigned := false

	// Parse each member, noting whether every one is a type.
	typeOnly := true
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF && p.err == nil {
		at := p.cur.start
		if p.cur.kind == tokExport {
			p.next()
			switch {
			case p.cur.kind == tokAssign:
				if !ns {
					assignAt, assigned = at, true
				}
				typeOnly = false
				p.skipToStmtEnd()
				continue
			case p.cur.kind == tokDefault || p.cur.kind == tokLBrace ||
				p.cur.kind == tokStar || p.isContextual("as"):
				// A default export, name list, re-export or global
				// export declares nothing.
				exported = true
				typeOnly = false
				p.skipToStmtEnd()
				continue
			}
			exported = true
		}

		// Parse the declaration, noting whether it is a type.
		start := p.cur.start
		switch {
		case p.cur.kind == tokVar || p.cur.kind == tokConst || p.cur.kind == tokFunction ||
			p.cur.kind == tokClass || p.isContextual("let") || p.isContextual("abstract"):
			typeOnly = typeOnly && p.constEnumNext()
			decls = append(decls, p.parseStmt())
		case p.cur.kind == tokImport:
			typeOnly = typeOnly && p.typeImportNext()
			p.skipAmbientImport()
		case p.isContextual("namespace") || p.isContextual("module"):
			st := p.save()
			p.next()
			if !p.cur.lineBefore && (p.cur.kind == tokIdent || p.cur.kind == tokString) {
				d, nested := p.parseTSNamespace(start)
				typeOnly = typeOnly && nested
				decls = append(decls, d)
				continue
			}
			p.restore(st)
			p.fail(ambientStatement, start)
		default:
			isType := p.isContextual("type") || p.isContextual("interface")
			if d, ok := p.tryParseTSStmt(); ok {
				typeOnly = typeOnly && isType
				decls = append(decls, d)
				continue
			}
			p.fail(ambientStatement, start)
		}
	}
	if assigned && exported && p.err == nil {
		p.fail(exportAssignWithOthers, assignAt)
	}
	if p.cur.kind == tokRBrace {
		p.next()
	}
	return decls, typeOnly
}

// Parse errors for code in an ambient context: a statement rather than a
// declaration in a namespace or module body, an initializer, and a function
// or method body.
const (
	ambientStatement      = "Statements are not allowed in ambient contexts."
	ambientInitializer    = "Initializers are not allowed in ambient contexts."
	ambientImplementation = "An implementation cannot be declared in ambient contexts."
)

func (p *parser) skipToStmtEnd() {
	// Skip tokens until semicolon, newline, or closing brace.
	for p.cur.kind != tokEOF && p.cur.kind != tokSemi && p.cur.kind != tokRBrace {
		if p.cur.kind == tokLBrace {
			p.skipBalanced(tokLBrace, tokRBrace)
			if p.cur.lineBefore {
				return
			}
			continue
		}
		p.next()
		if p.cur.lineBefore {
			return
		}
	}
	if p.cur.kind == tokSemi {
		p.next()
	}
}

func (p *parser) skipToBlockOrSemi() {
	// Advance past a declaration header and either its block body or terminating semicolon.
	for p.cur.kind != tokEOF && p.cur.kind != tokSemi && p.cur.kind != tokLBrace {
		p.next()
		if p.cur.lineBefore && p.cur.kind != tokLBrace {
			return
		}
	}
	if p.cur.kind == tokLBrace {
		p.skipBalanced(tokLBrace, tokRBrace)
		return
	}
	if p.cur.kind == tokSemi {
		p.next()
	}
}

func (p *parser) skipBalanced(open, closeKind tokenKind) {
	// Consume a balanced pair of delimiters.
	if p.cur.kind != open {
		return
	}
	depth := 0
	for p.cur.kind != tokEOF {
		if p.cur.kind == open {
			depth++
		} else if p.cur.kind == closeKind {
			depth--
			p.next()
			if depth == 0 {
				return
			}
			continue
		}
		p.next()
	}
}

func (p *parser) skipTypeArgsOrParams() bool {
	// Skip a balanced '<...>' type parameter or type argument list.
	if p.cur.kind != tokLT {
		return false
	}
	depth := 0
	for p.cur.kind != tokEOF {
		switch p.cur.kind {
		case tokLT:
			depth++
			p.next()
		case tokGT:
			depth--
			p.next()
			if depth == 0 {
				return true
			}
		case tokShr: // '>>' closes two angle brackets
			depth -= 2
			p.next()
			if depth <= 0 {
				return true
			}
		case tokUShr: // '>>>' closes three angle brackets
			depth -= 3
			p.next()
			if depth <= 0 {
				return true
			}
		case tokLBrace:
			p.skipBalanced(tokLBrace, tokRBrace)
		case tokLParen:
			p.skipBalanced(tokLParen, tokRParen)
		case tokLBracket:
			p.skipBalanced(tokLBracket, tokRBracket)
		case tokSemi:
			return false
		default:
			p.next()
		}
	}
	return false
}

// skipTSType skips a TypeScript type annotation expression.
func (p *parser) skipTSType() {
	// Consume leading union/intersection bars if present.
	for p.cur.kind == tokPipe || p.cur.kind == tokAmp {
		p.next()
	}
	p.skipTSTypePrimary()
	// Consume postfix array brackets, unions, intersections, and conditional types.
	for p.cur.kind != tokEOF {
		if p.cur.kind == tokLBracket && !p.cur.lineBefore {
			p.skipBalanced(tokLBracket, tokRBracket)
			continue
		}
		if p.cur.kind == tokPipe || p.cur.kind == tokAmp {
			p.next()
			p.skipTSTypePrimary()
			continue
		}
		if p.cur.kind == tokExtends && !p.cur.lineBefore {
			p.next()
			p.skipTSTypePrimary()
			if p.cur.kind == tokQuestion {
				p.next()
				p.skipTSType()
				if p.cur.kind == tokColon {
					p.next()
					p.skipTSType()
				}
			}
			continue
		}
		break
	}
}

func (p *parser) skipTSTypePrimary() {
	// Skip a single primary TypeScript type atom (function type, object type, tuple, typeof, literal, or named ref).
	switch p.cur.kind {
	case tokLParen:
		p.skipBalanced(tokLParen, tokRParen)
		if p.cur.kind == tokArrow {
			p.next()
			p.skipTSType()
		}
		return
	case tokLBrace:
		p.skipBalanced(tokLBrace, tokRBrace)
		return
	case tokLBracket:
		p.skipBalanced(tokLBracket, tokRBracket)
		return
	case tokLT:
		p.skipTypeArgsOrParams()
		if p.cur.kind == tokLParen {
			p.skipBalanced(tokLParen, tokRParen)
			if p.cur.kind == tokArrow {
				p.next()
				p.skipTSType()
			}
		}
		return
	case tokTypeof:
		// A type query names a value: an entity name, this, or import(...).
		p.next()
		if p.cur.kind != tokIdent && p.cur.kind != tokThis && p.cur.kind != tokImport {
			p.fail(unexpectedToken(p.lex.src, p.cur.start), p.cur.start)
			return
		}
		p.skipTSTypePrimary()
		return
	case tokNew:
		p.next()
		p.skipTSTypePrimary()
		return
	case tokMinus:
		p.next()
		p.next()
		return
	case tokString, tokNumber, tokBigInt, tokTrue, tokFalse, tokNull, tokVoid, tokThis, tokNoSubTemplate, tokConst:
		// const is the type of an `as const` assertion.
		p.next()
		return
	}

	// Handle contextual type prefix keywords like keyof, readonly, unique, infer.
	if p.isContextual("keyof") || p.isContextual("readonly") || p.isContextual("unique") || p.isContextual("infer") {
		p.next()
		p.skipTSTypePrimary()
		return
	}
	if p.cur.kind == tokIdent {
		p.next()
		for p.cur.kind == tokDot {
			p.next()
			if p.cur.kind == tokIdent {
				p.next()
			}
		}
		if p.cur.kind == tokLT {
			p.skipTypeArgsOrParams()
		}
		if p.isContextual("is") && !p.cur.lineBefore {
			p.next()
			p.skipTSType()
		}
		return
	}

	// An import type: import("m").Name.
	if p.cur.kind == tokImport {
		p.next()
		p.skipBalanced(tokLParen, tokRParen)
		for p.cur.kind == tokDot {
			p.next()
			p.advance()
		}
		return
	}

	// No other token starts a type.
	p.fail("Unexpected token", p.cur.start)
}

func (p *parser) parseVarDecl(inForHead bool) *VarDecl {
	// Parse var/let/const followed by comma-separated declarators.
	start := p.cur.start
	var kind VarKind
	using := false
	switch {
	case p.cur.kind == tokVar:
		kind = VarKindVar
	case p.cur.kind == tokConst:
		kind = VarKindConst
	case p.isContextual("using"), p.isContextual("await"):
		kind, using = VarKindConst, true
		if p.isContextual("await") {
			p.next()
		}
	default:
		kind = VarKindLet
	}
	keyword := p.lex.src[start:p.cur.end]
	p.next()

	// Parse the comma separated declarators, each with an optional type annotation and initializer.
	var declBuf [2]VarDeclarator
	decls := declBuf[:0]
	for {
		dStart := p.cur.start
		pat := p.parsePattern()
		if p.err != nil {
			return nil
		}
		// A lexical declaration may not bind let.
		if kind != VarKindVar {
			p.checkNoLetBinding(pat, keyword)
		}
		if p.typescript && p.cur.kind == tokBang {
			p.next()
		}
		typed := p.typescript && p.cur.kind == tokColon
		if typed {
			p.next()
			p.skipTSType()
		}
		var init Expr
		if p.cur.kind == tokAssign {
			p.next()
			// An ambient const without a type may hold its value, as
			// TypeScript's literal constants do.
			if p.inAmbient > 0 && (kind != VarKindConst || typed) {
				p.fail(ambientInitializer, p.cur.start)
				return nil
			}
			init = p.parseAssignExpr(!inForHead)
			if p.err != nil {
				return nil
			}
		} else if using && !inForHead {
			p.fail("Missing initializer in using declaration", p.prevEnd)
			return nil
		} else if !inForHead && p.inAmbient == 0 {
			// psychoscript places a missing initializer at the declarator's end.
			if p.missingInit(kind, pat, p.prevEnd) {
				return nil
			}
		}
		end := pat.Span().End
		if init != nil {
			end = init.Span().End
		}
		decls = append(decls, VarDeclarator{Sp: Span{Start: dStart, End: end}, ID: pat, Init: init})
		if p.cur.kind != tokComma {
			break
		}
		p.next()
	}
	if !inForHead {
		p.consumeSemi()
	}
	return p.arena.varDecl(VarDecl{
		Sp:      Span{Start: start, End: decls[len(decls)-1].Sp.End},
		Kind:    kind,
		Declare: p.inAmbient > 0,
		Decls:   p.arena.copyVarDecls(decls),
		Using:   using,
	})
}

// checkNoLetBinding rejects any identifier named let bound inside pat.
func (p *parser) checkNoLetBinding(pat Pattern, keyword string) {
	switch pt := pat.(type) {
	case *IdentPattern:
		if pt.Name == "let" {
			p.failSemantic(letBindingMessage(keyword), pt.Sp.Start)
		}
	case *ArrayPattern:
		for _, el := range pt.Elems {
			if el.Pattern != nil {
				p.checkNoLetBinding(el.Pattern, keyword)
			}
		}
	case *ObjectPattern:
		for _, prop := range pt.Props {
			p.checkNoLetBinding(prop.Value, keyword)
		}
	}
}

// asyncStart returns where a function whose function keyword is at fn
// starts: at the async keyword before it when async.
func (p *parser) asyncStart(async bool, fn uint32) uint32 {
	if !async {
		return fn
	}
	if i := strings.LastIndex(p.lex.src[:fn], "async"); i >= 0 {
		return uint32(i)
	}
	return fn
}

func (p *parser) parseFuncDecl(isAsync, isDeclare bool) *FuncDecl {
	// Parse function [*] name (params) { body }, where new.target is allowed.
	start := p.cur.start
	fnStart := p.asyncStart(isAsync, start)
	p.expect(tokFunction)

	// Read the generator star and the name, which binds in the outer
	// context; the rest is in the function's.
	isGen := false
	if p.cur.kind == tokStar {
		isGen = true
		p.next()
	}
	nameTok := p.expectIdentName()
	defer p.enterFunction(isGen)()
	if p.typescript && p.cur.kind == tokLT {
		p.skipTypeArgsOrParams()
	}
	params := p.parseParamList(false)
	if p.typescript && p.cur.kind == tokColon {
		p.next()
		p.skipTSType()
	}

	// Handle TypeScript overload signature (no body).
	if p.typescript && p.cur.kind != tokLBrace {
		p.consumeSemi()
		return &FuncDecl{Sp: Span{Start: start, End: p.cur.start}, Name: nameTok.text,
			NameSpan: Span{Start: nameTok.start, End: nameTok.end}, Declare: true}
	}
	if p.inAmbient > 0 {
		p.fail(ambientImplementation, p.cur.start)
		return nil
	}

	// Parse the body inside the function context.
	body := p.parseFuncBody(funcCtx{
		params:   params,
		name:     nameTok.text,
		nameAt:   nameTok.start,
		isAsync:  isAsync,
		isGen:    isGen,
		start:    fnStart,
		bodyless: true,
	})

	// Report a body error and build the declaration node.
	if p.err != nil {
		return nil
	}
	return p.arena.funcDecl(FuncDecl{
		Sp:        Span{Start: start, End: body.Sp.End},
		Name:      nameTok.text,
		NameSpan:  Span{Start: nameTok.start, End: nameTok.end},
		Params:    params,
		Body:      body,
		Async:     isAsync,
		Generator: isGen,
		Declare:   isDeclare,
		Sloppy:    !p.strict,
	})
}

func (p *parser) parseParamList(isCtor bool) []FuncParam {
	// Parse '(' [param (',' param)*] ')'.
	p.expect(tokLParen)
	var paramBuf [6]FuncParam
	params := paramBuf[:0]
	for p.cur.kind != tokRParen && p.cur.kind != tokEOF && p.err == nil {
		// oxc refuses a parameter decorator in JavaScript as it reads it.
		if p.cur.kind == tokAt {
			if p.typescript {
				p.failUnsupported("SyntaxError: Decorators are not supported.", p.cur.start)
			} else {
				p.fail("Decorators are not valid here", p.cur.start)
			}
			return nil
		}
		pStart := p.cur.start
		// Reject TypeScript parameter properties unless inside an ambient declaration.
		if p.typescript && p.isParamModifier() {
			if p.inAmbient == 0 {
				p.failUnsupported("SyntaxError: TypeScript parameter properties are not supported. Declare and assign the field in the constructor instead.", pStart)
				return nil
			}
			for p.isParamModifier() {
				p.next()
			}
		}
		// Skip TypeScript 'this: Type' pseudo-parameter.
		if p.typescript && p.cur.kind == tokThis {
			p.next()
			if p.cur.kind == tokColon {
				p.next()
				p.skipTSType()
			}
			if p.cur.kind == tokComma {
				p.next()
			}
			continue
		}
		isRest := false
		restAt := p.cur.start
		if p.cur.kind == tokSpread {
			isRest = true
			p.next()
		}
		pat := p.parsePattern()
		if p.err != nil {
			return nil
		}
		if p.typescript && p.cur.kind == tokQuestion {
			p.next()
		}
		if p.typescript && p.cur.kind == tokColon {
			p.next()
			p.skipTSType()
		}
		var def Expr
		if p.cur.kind == tokAssign {
			if isRest {
				p.failDefinite("Unexpected token", p.cur.start)
				return nil
			}
			p.next()
			def = p.parseAssignExpr(true)
		}
		end := pat.Span().End
		if def != nil {
			end = def.Span().End
		}
		params = append(params, FuncParam{Sp: Span{Start: pStart, End: end}, Pattern: pat, Default: def, Rest: isRest})
		if p.cur.kind == tokComma {
			// A rest parameter ends the list, without a trailing comma.
			if isRest {
				p.failRestComma("A rest parameter must be last in a parameter list", restAt, tokRParen)
				return nil
			}
			p.next()
			continue
		}
		break
	}
	_ = isCtor
	p.expect(tokRParen)
	return p.arena.copyParams(params)
}

func (p *parser) isParamModifier() bool {
	return p.isContextual("public") || p.isContextual("private") ||
		p.isContextual("protected") || p.isContextual("readonly") || p.isContextual("override")
}

func (p *parser) parseClassDecl(isDeclare, isAbstract bool) *ClassDecl {
	// Parse class Name [extends Super] { members... }.
	start := p.cur.start
	p.expect(tokClass)

	// A class, from its name on, is strict code.
	outer := p.strict
	p.strict = true
	defer func() { p.strict = outer }()
	if p.cur.kind == tokLBrace || p.cur.kind == tokExtends {
		p.fail("A class name is required", start)
		return nil
	}
	nameTok := p.expectIdentName()
	p.checkBinding(nameTok.text, nameTok.start, true)
	if p.typescript && p.cur.kind == tokLT {
		p.skipTypeArgsOrParams()
	}

	// Parse the extends and implements clauses.
	var sup Expr
	if p.cur.kind == tokExtends {
		p.next()
		sup = p.parseLeftHandSideExpr()
		if p.typescript && p.cur.kind == tokLT {
			p.skipTypeArgsOrParams()
		}
	}
	if p.typescript && p.isContextual("implements") {
		p.next()
		for p.cur.kind != tokLBrace && p.cur.kind != tokEOF {
			p.skipTSType()
			if p.cur.kind == tokComma {
				p.next()
				continue
			}
			break
		}
	}

	// Parse the class body and build the declaration node.
	members, end, tsErr := p.parseClassBody(isAbstract)
	if p.err != nil {
		return nil
	}
	return p.arena.classDecl(ClassDecl{
		TSErr:    tsErr,
		Sp:       Span{Start: start, End: end},
		Name:     nameTok.text,
		NameSpan: Span{Start: nameTok.start, End: nameTok.end},
		Super:    sup,
		Members:  members,
		Declare:  isDeclare,
		Abstract: isAbstract,
	})
}

// parseClassBody parses a class body and returns its members, where it
// ends and, in TypeScript, the class check error classTSError finds.
// abstract reports an abstract class.
func (p *parser) parseClassBody(abstract bool) ([]ClassMember, uint32, *CompileError) {
	// Parse '{' classMember* '}'.
	p.expect(tokLBrace)
	p.inClass++
	defer func() { p.inClass-- }()

	// Collect this body's elements for the TypeScript class checks.
	outerTS := p.tsMembers
	p.tsMembers = nil
	defer func() { p.tsMembers = outerTS }()

	// Open the body's private name scope; closing it resolves its uses.
	p.privates = append(p.privates, privateScope{})
	defer p.closePrivateScope()

	// Parse members until the closing brace.
	var memberBuf [8]ClassMember
	members := memberBuf[:0]
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF && p.err == nil {
		if p.cur.kind == tokSemi {
			p.next()
			continue
		}
		if p.cur.kind == tokAt && (p.typescript || !p.parseDecorators()) {
			p.failUnsupported("SyntaxError: Decorators are not supported.", p.cur.start)
			return nil, 0, nil
		}
		if p.skipIndexSignature() {
			p.tsMembers = append(p.tsMembers, tsMember{kind: tsOther})
			continue
		}
		m, ok := p.parseClassMember()
		if p.err != nil {
			return nil, 0, nil
		}
		if ok {
			members = append(members, m)
		}
	}
	closeTok := p.expect(tokRBrace)
	copied := p.arena.copyClassMembers(members)
	if !p.typescript {
		return copied, closeTok.end, nil
	}
	return copied, closeTok.end, classTSError(p.tsMembers, abstract, p.inAmbient > 0)
}

// skipIndexSignature skips a TypeScript index signature class member,
// [key: Type]: Type, after optional static and readonly modifiers, and
// reports whether there was one. It has no runtime effect.
func (p *parser) skipIndexSignature() bool {
	// Only TypeScript has index signatures.
	if !p.typescript {
		return false
	}

	// Look past the modifiers for [name: so a computed member name stays.
	st := p.save()
	for p.isContextual("static") || p.isContextual("readonly") {
		p.next()
	}
	open := p.save()
	if p.cur.kind == tokLBracket {
		p.next()
		if p.cur.kind == tokIdent {
			p.next()
			if p.cur.kind == tokColon {
				p.restore(open)
				p.skipBalanced(tokLBracket, tokRBracket)
				p.expect(tokColon)
				p.skipTSType()
				p.consumeSemi()
				return true
			}
		}
	}
	p.restore(st)
	return false
}

// endsMemberName reports whether the token after a modifier word makes the
// word the member's name instead: a method's parameters, a field's
// initializer or end, a type annotation, or TypeScript's optional ? and
// definite ! marks and type parameters.
func (p *parser) endsMemberName() bool {
	switch p.cur.kind {
	case tokLParen, tokAssign, tokSemi, tokColon, tokRBrace:
		return true
	case tokQuestion, tokBang, tokLT:
		return p.typescript
	}
	return false
}

func (p *parser) parseClassMember() (ClassMember, bool) {
	// Parse modifiers, static block, method, accessor, or field inside a
	// class body.
	start := p.cur.start

	// Restore the new.target and yield contexts the member's parts set:
	// new.target is allowed past the key, and yield is a function's own.
	outerNewTarget, outerYield := p.newTarget, p.yield
	defer func() { p.newTarget, p.yield = outerNewTarget, outerYield }()

	// Read the modifiers into these.
	isStatic := false
	isDeclare := false
	isAbstract := false
	isAsync := false
	isGen := false
	kind := ClassMethod

	// Where the declare, abstract, readonly and async modifiers start, for
	// the errors that name them; zero when absent, as a member never starts
	// a program.
	var declareAt, abstractAt, readonlyAt, asyncAt uint32

	// Consume leading TS/JS member modifiers.
	for {
		if p.escapedWord("static") && p.peekKind() == tokLBrace {
			p.failEscapedKeyword()
			return ClassMember{}, false
		}
		if p.isContextual("static") {
			st := p.save()
			p.next()
			if p.cur.kind == tokLBrace {
				outerStatic := p.staticBlock
				p.staticBlock = true
				p.newTarget, p.yield = true, false
				body := p.parseBlock()
				p.staticBlock = outerStatic
				if p.err != nil {
					return ClassMember{}, false
				}
				p.tsMembers = append(p.tsMembers, tsMember{kind: tsOther})
				return ClassMember{Sp: Span{Start: start, End: body.Sp.End}, Kind: ClassStaticBlock, Static: true, StaticBody: body}, true
			}
			if !p.endsMemberName() {
				isStatic = true
				continue
			}
			p.restore(st)
			break
		}
		if p.typescript && (p.isContextual("public") || p.isContextual("private") || p.isContextual("protected") ||
			p.isContextual("readonly") || p.isContextual("override") || p.isContextual("declare") || p.isContextual("abstract")) {
			st := p.save()
			w, at := p.cur.text, p.cur.start
			p.next()
			if !p.endsMemberName() {
				switch w {
				case "declare":
					isDeclare, declareAt = true, at
				case "abstract":
					isAbstract, abstractAt = true, at
				case "readonly":
					readonlyAt = at
				}
				continue
			}
			p.restore(st)
			break
		}
		break
	}

	// Recognize the accessor keyword of an auto-accessor field: it must be
	// followed by a key on the same line.
	autoAccessor := false
	if p.isContextual("accessor") {
		st := p.save()
		p.next()
		if !p.cur.lineBefore && p.cur.kind != tokLParen && p.cur.kind != tokAssign && p.cur.kind != tokSemi && p.cur.kind != tokColon && p.cur.kind != tokRBrace {
			autoAccessor = true
		} else {
			p.restore(st)
		}
	}

	// Recognize the async and generator markers of a member.
	if !autoAccessor && p.isContextual("async") {
		st := p.save()
		at := p.cur.start
		p.next()
		if !p.cur.lineBefore && p.cur.kind != tokLParen && p.cur.kind != tokAssign && p.cur.kind != tokSemi && p.cur.kind != tokColon {
			isAsync, asyncAt = true, at
		} else {
			p.restore(st)
		}
	}
	if p.cur.kind == tokStar {
		isGen = true
		p.next()
	}
	if !isAsync && !isGen && (p.isContextual("get") || p.isContextual("set")) {
		st := p.save()
		w := p.cur.text
		p.next()
		if p.cur.kind != tokLParen && p.cur.kind != tokAssign && p.cur.kind != tokSemi && p.cur.kind != tokColon && p.cur.kind != tokRBrace {
			if w == "get" {
				kind = ClassGetter
			} else {
				kind = ClassSetter
			}
		} else {
			p.restore(st)
		}
	}

	// Parse property key (private, computed or static). A private name is
	// declared once the member is known not to be an overload signature,
	// which declares nothing.
	computed, private := false, false
	var keyExpr Expr
	var keyName string
	keyAt := p.cur.start
	if p.cur.kind == tokPrivateIdent {
		private, keyName = true, p.cur.text
		p.next()
	} else if p.cur.kind == tokLBracket {
		computed = true
		p.next()
		// Skip TS index signature [k: string]: T.
		if p.typescript && p.cur.kind == tokIdent {
			st := p.save()
			p.next()
			if p.cur.kind == tokColon {
				p.skipTSType()
				p.expect(tokRBracket)
				if p.cur.kind == tokColon {
					p.next()
					p.skipTSType()
				}
				p.consumeSemi()
				p.tsMembers = append(p.tsMembers, tsMember{kind: tsOther})
				return ClassMember{}, false
			}
			p.restore(st)
		}
		keyExpr = p.parseAssignExpr(true)
		p.expect(tokRBracket)
		if keyExpr != nil {
			keyAt = unwrapParens(keyExpr).Span().Start
		}
	} else {
		keyExpr, keyName = p.parsePropertyKey()
	}
	if p.err != nil {
		return ClassMember{}, false
	}

	// Name the member for the TypeScript class checks.
	tm := tsMember{abstract: isAbstract, keyAt: keyAt}
	switch {
	case computed:
		tm.name, tm.named = staticKeyName(keyExpr)
	case !private:
		tm.name, tm.named = keyName, true
	}
	ctor := !isStatic && !computed && !private && keyName == "constructor"

	// Optional '?' or '!' on TS class field/method.
	optional := false
	if p.typescript && (p.cur.kind == tokQuestion || p.cur.kind == tokBang) {
		optional = p.cur.kind == tokQuestion
		p.next()
	}
	if p.typescript && p.cur.kind == tokLT {
		p.skipTypeArgsOrParams()
	}

	// Distinguish method vs field.
	if p.cur.kind == tokLParen {
		accessor := kind == ClassGetter || kind == ClassSetter
		if p.typescript && !accessor {
			// A method or constructor refuses the property modifiers.
			if !p.methodModifiers(ctor, declareAt, readonlyAt) {
				return ClassMember{}, false
			}
		}
		paramsAt := p.cur.start
		p.newTarget, p.yield = true, isGen
		params := p.parseParamList(keyName == "constructor")
		if p.typescript && p.cur.kind == tokColon {
			p.next()
			p.skipTSType()
		}
		bodyless := p.typescript && p.cur.kind != tokLBrace
		tm.kind, tm.ctor = tsMethod, ctor
		tm.sig = methodSig(bodyless, accessor, isAbstract, optional)
		if bodyless {
			p.consumeSemi()
			if p.err == nil {
				p.checkMethodDef(isAbstract, private, ctor, false, accessor, keyName, keyAt, declareAt)
			}
			if p.typescript {
				p.tsMembers = append(p.tsMembers, tm)
			}
			return ClassMember{}, false
		}
		if p.inAmbient > 0 {
			p.fail(ambientImplementation, p.cur.start)
			return ClassMember{}, false
		}
		body := p.parseFuncBody(funcCtx{params: params, isAsync: isAsync, isGen: isGen, unique: true, start: paramsAt, bodyless: true})
		if p.err != nil {
			return ClassMember{}, false
		}
		p.checkClassMemberName(kind, isStatic, computed, private, keyExpr, keyName, keyAt, isAsync, isGen)
		if accessor {
			p.checkAccessor(kind == ClassGetter, params, paramsAt)
		}
		if private && !p.declarePrivate(keyName, kind) {
			p.repeatPrivate(keyName, keyAt)
		}
		if p.typescript && !p.checkMethodDef(isAbstract, private, ctor, true, accessor, p.keyText(keyName, keyExpr), keyAt, declareAt) {
			return ClassMember{}, false
		}
		if p.typescript {
			p.tsMembers = append(p.tsMembers, tm)
		}

		// The method's text starts after static and the TypeScript modifiers.
		textAt := start
		if isStatic || p.typescript {
			textAt = methodTextStart(p.lex.src, start, keyAt)
		}
		return ClassMember{
			Sp:       Span{Start: start, End: body.Sp.End},
			Kind:     kind,
			Static:   isStatic,
			Computed: computed,
			Private:  private,
			Key:      keyExpr,
			KeyName:  keyName,
			Method: p.arena.funcExpr(FuncExpr{
				Sp:        Span{Start: textAt, End: body.Sp.End},
				Name:      keyName,
				Params:    params,
				Body:      body,
				Async:     isAsync,
				Generator: isGen,
				Method:    true,
				ParamsAt:  paramsAt,
			}),
			Declare:  isDeclare,
			Abstract: isAbstract,
		}, true
	}

	// Class field declaration: refuse the identifier constructor, then
	// declare a private name.
	if p.constructorField(isStatic, computed, private, keyExpr, keyName) {
		return ClassMember{}, false
	}
	if private && !p.declarePrivate(keyName, kind) {
		p.repeatPrivate(keyName, keyAt)
	}

	// Read the type and the initializer, which has no yield context.
	typed := false
	if p.typescript && p.cur.kind == tokColon {
		typed = true
		p.next()
		p.skipTSType()
	}
	var val Expr
	if p.cur.kind == tokAssign {
		p.next()
		p.newTarget, p.yield = true, false
		val = p.parseAssignExpr(true)
	}
	p.consumeSemi()
	if p.err != nil {
		return ClassMember{}, false
	}
	p.checkClassMemberName(ClassField, isStatic, computed, private, keyExpr, keyName, keyAt, false, false)

	// Check the field as oxc's parse_property_declaration does: async is a
	// method modifier, an abstract field has no private name and no
	// initializer, and an ambient one has an initializer only when it is
	// readonly with no type.
	switch {
	case asyncAt != 0:
		p.fail("'async' modifier cannot be used here.", asyncAt)
	case isAbstract && private:
		p.fail("'abstract' modifier cannot be used with a private identifier.", abstractAt)
	case isAbstract && val != nil:
		p.fail("Property '"+p.keyText(keyName, keyExpr)+"' cannot have an initializer because it is marked abstract.", keyAt)
	case val != nil && (p.inAmbient > 0 || isDeclare) && (readonlyAt == 0 || typed):
		p.fail(ambientInitializer, val.Span().Start)
	}
	if p.err != nil {
		return ClassMember{}, false
	}
	tm.kind = tsProperty
	if p.typescript {
		p.tsMembers = append(p.tsMembers, tm)
	}
	if isDeclare || isAbstract {
		return ClassMember{}, false
	}
	end := p.cur.start
	if val != nil {
		end = val.Span().End
	}
	return ClassMember{
		Sp:           Span{Start: start, End: end},
		Kind:         ClassField,
		Static:       isStatic,
		Computed:     computed,
		Private:      private,
		Key:          keyExpr,
		KeyName:      keyName,
		Value:        val,
		AutoAccessor: autoAccessor,
	}, true
}

// methodModifiers fails on the modifiers a TypeScript method or
// constructor refuses, declare and readonly, naming the first in the
// source, as oxc's verify_modifiers does before parsing the method. It
// reports whether the member may go on.
func (p *parser) methodModifiers(ctor bool, declareAt, readonlyAt uint32) bool {
	if declareAt != 0 && (readonlyAt == 0 || declareAt < readonlyAt) {
		if ctor {
			p.fail("'declare' modifier cannot appear on a constructor declaration.", declareAt)
		} else {
			p.fail("'declare' modifier cannot appear on class elements of this kind.", declareAt)
		}
		return false
	}
	if readonlyAt != 0 {
		p.fail("'readonly' modifier can only appear on a property declaration or index signature.", readonlyAt)
		return false
	}
	return true
}

// checkMethodDef runs oxc's checks on a TypeScript method once its body,
// if any, is parsed: an abstract method has no private name and no body,
// a constructor is not abstract, and an accessor takes no declare
// modifier. name is how an error names the key. It reports whether the
// method passed.
func (p *parser) checkMethodDef(abstract, private, ctor, hasBody, accessor bool, name string, keyAt, declareAt uint32) bool {
	switch {
	case abstract && private:
		p.fail("'abstract' modifier cannot be used with a private identifier.", keyAt)
	case abstract && ctor:
		p.fail("'abstract' modifier can only appear on a class, method, or property declaration.", keyAt)
	case abstract && hasBody && accessor:
		p.fail("Accessor '"+name+"' cannot have an implementation because it is marked abstract.", keyAt)
	case abstract && hasBody:
		p.fail("Method '"+name+"' cannot have an implementation because it is marked abstract.", keyAt)
	case accessor && declareAt != 0:
		p.fail("'declare' modifier cannot be used here.", declareAt)
	}
	return p.err == nil
}

// keyText is how oxc names a class member key in an error (prop_name): an
// identifier's name or a string's value, computed or not, and otherwise
// the key's source text. keyExpr is nil for a private name.
func (p *parser) keyText(keyName string, keyExpr Expr) string {
	switch k := keyExpr.(type) {
	case nil:
		return keyName
	case *IdentExpr:
		return k.Name
	case *StrLit:
		return k.Val
	case *ParenExpr:
		if s, ok := k.Expr.(*StrLit); ok {
			return s.Val
		}
	}
	sp := unwrapParens(keyExpr).Span()
	return p.lex.src[sp.Start:sp.End]
}

func (p *parser) parseIf() *IfStmt {
	// Parse if (test) cons [else alt].
	start := p.cur.start
	p.expect(tokIf)
	p.expect(tokLParen)
	test := p.parseExpr(true)
	p.expect(tokRParen)
	cons := p.parseSubStmt(true, false)
	if p.err != nil {
		return nil
	}

	// Parse the optional else branch and build the node.
	var alt Stmt
	end := cons.Span().End
	if p.cur.kind == tokElse {
		p.next()
		alt = p.parseSubStmt(true, false)
		if p.err != nil {
			return nil
		}
		end = alt.Span().End
	}
	return p.arena.ifStmt(IfStmt{Sp: Span{Start: start, End: end}, Test: test, Cons: cons, Alt: alt})
}

func (p *parser) parseWhile() *WhileStmt {
	// Parse while (test) body.
	start := p.cur.start
	p.expect(tokWhile)
	p.expect(tokLParen)
	test := p.parseExpr(true)
	p.expect(tokRParen)

	// Parse the body inside the loop context.
	p.inLoop++
	body := p.parseSubStmt(false, false)
	p.inLoop--
	if p.err != nil {
		return nil
	}
	return &WhileStmt{Sp: Span{Start: start, End: body.Span().End}, Test: test, Body: body}
}

func (p *parser) parseDoWhile() *DoWhileStmt {
	// Parse do body while (test);.
	start := p.cur.start
	p.expect(tokDo)
	p.inLoop++
	body := p.parseSubStmt(false, false)
	p.inLoop--

	// Parse the while test and the optional semicolon.
	p.expect(tokWhile)
	p.expect(tokLParen)
	test := p.parseExpr(true)
	closeTok := p.expect(tokRParen)
	if p.cur.kind == tokSemi {
		p.next()
	}
	if p.err != nil {
		return nil
	}
	return &DoWhileStmt{Sp: Span{Start: start, End: closeTok.end}, Body: body, Test: test}
}

// missingInit refuses a declarator without an initializer that needs one:
// a destructuring pattern, or a const binding, which acorn reads as wanting
// one at the declarator's end. It reports whether it failed.
func (p *parser) missingInit(kind VarKind, pat Pattern, end uint32) bool {
	if _, plain := pat.(*IdentPattern); !plain {
		p.fail("Complex binding patterns require an initialization value", end)
		return true
	}
	if kind == VarKindConst {
		p.fail(unexpectedToken(p.lex.src, end), end)
		return true
	}
	return false
}

func (p *parser) parseFor() Stmt {
	// Parse for [await] (init; test; update) or for [await] (left in/of right).
	start := p.cur.start
	p.expect(tokFor)
	isAwait := false
	if p.escapedWord("await") {
		p.failEscapedKeyword()
		return nil
	}
	if p.isContextual("await") {
		if !p.allowAwaitOp() {
			if p.inFunc == 0 && p.syncModule {
				off := p.cur.start
				p.err = &CompileError{
					Kind:    DiagnosticParseError,
					Message: "SyntaxError: Top-level `for await` is not supported in synchronous modules.",
					Offset:  &off,
				}
			} else {
				p.fail("`for await` loops are only allowed within async functions and at the top levels of modules", p.cur.start)
			}
			return nil
		}
		isAwait = true
		p.next()
	}
	p.expect(tokLParen)

	// Parse the init clause, which is a declaration, an expression or empty.
	var initDecl *VarDecl
	var initExpr Expr
	if p.cur.kind != tokSemi {
		if p.cur.kind == tokVar || p.cur.kind == tokConst || (p.isContextual("let") && p.looksLikeLetDecl()) || p.looksLikeUsingDecl(true) {
			initDecl = p.parseVarDecl(true)
		} else {
			initExpr = p.parseExpr(false)
		}
		if p.err != nil {
			return nil
		}
		// Detect for-in / for-of / for-await-of.
		if p.escapedWord("of") {
			p.failEscapedKeyword()
			return nil
		}
		if p.cur.kind == tokIn || p.isContextual("of") {
			isOf := p.isContextual("of")
			p.checkForHead(initDecl, initExpr, isOf, isAwait)
			if p.err != nil {
				return nil
			}
			p.next()
			var right Expr
			if isOf {
				right = p.parseAssignExpr(true)
			} else {
				right = p.parseExpr(true)
			}
			p.expect(tokRParen)
			p.inLoop++
			body := p.parseSubStmt(false, false)
			p.inLoop--
			if p.err != nil {
				return nil
			}
			return p.arena.forInOfStmt(ForInOfStmt{
				Sp:       Span{Start: start, End: body.Span().End},
				IsOf:     isOf,
				IsAwait:  isAwait,
				LeftDecl: initDecl,
				LeftExpr: initExpr,
				Right:    right,
				Body:     body,
			})
		}
	}

	// A declaration heading a plain for loop needs its initializers too.
	if initDecl != nil && !initDecl.Using {
		for _, d := range initDecl.Decls {
			if d.Init == nil && p.missingInit(initDecl.Kind, d.ID, d.Sp.End) {
				return nil
			}
		}
	}

	// Parse the for-await marker and the remaining clauses.
	if isAwait {
		p.fail("Unexpected token", p.cur.start)
		return nil
	}
	p.expect(tokSemi)

	// Parse the optional test and update expressions.
	var test, update Expr
	if p.cur.kind != tokSemi {
		test = p.parseExpr(true)
	}
	p.expect(tokSemi)
	if p.cur.kind != tokRParen {
		update = p.parseExpr(true)
	}
	p.expect(tokRParen)

	// Parse the body inside the loop context and build the node.
	p.inLoop++
	body := p.parseSubStmt(false, false)
	p.inLoop--
	if p.err != nil {
		return nil
	}
	return p.arena.forStmt(ForStmt{
		Sp:       Span{Start: start, End: body.Span().End},
		InitDecl: initDecl,
		InitExpr: initExpr,
		Test:     test,
		Update:   update,
		Body:     body,
	})
}

func (p *parser) parseReturn() *ReturnStmt {
	// Parse return [expr]; with no-line-terminator restriction.
	tok := p.expect(tokReturn)
	if p.staticBlock {
		p.fail("'return' outside of function", tok.start)
		return nil
	}
	var arg Expr
	end := tok.end
	if p.cur.kind != tokSemi && p.cur.kind != tokRBrace && p.cur.kind != tokEOF && !p.cur.lineBefore {
		arg = p.parseExpr(true)
		if arg != nil {
			end = arg.Span().End
		}
	}
	p.consumeSemi()
	return p.arena.returnStmt(ReturnStmt{Sp: Span{Start: tok.start, End: end}, Arg: arg})
}

// parseWith parses with (object) body, which strict code may not contain:
// oxc's semantic pass reports that as it leaves the statement.
func (p *parser) parseWith() Stmt {
	// Read the object and the body; the compiler refuses it at run time.
	tok := p.expect(tokWith)
	p.expect(tokLParen)
	obj := p.parseExpr(true)
	p.expect(tokRParen)
	if p.err != nil {
		return nil
	}
	body := p.parseSubStmt(false, false)
	if p.err != nil {
		return nil
	}

	// Strict code refuses the statement once it is read.
	if p.strict {
		p.failSemanticLeave("'with' in strict mode", tok.start, body.Span().End)
	}
	return &WithStmt{Sp: Span{Start: tok.start, End: body.Span().End}, Object: obj, Body: body}
}

func (p *parser) parseThrow() *ThrowStmt {
	// Parse throw expr; forbidding a newline immediately after 'throw'.
	tok := p.expect(tokThrow)
	if p.cur.lineBefore {
		p.fail("Illegal newline after throw", tok.start)
		return nil
	}
	arg := p.parseExpr(true)
	if p.err != nil {
		return nil
	}
	p.consumeSemi()
	return &ThrowStmt{Sp: Span{Start: tok.start, End: arg.Span().End}, Arg: arg}
}

func (p *parser) parseBreak() *BreakStmt {
	// Parse break [label];.
	tok := p.expect(tokBreak)
	label := ""
	end := tok.end
	if p.cur.kind == tokIdent && !p.cur.lineBefore {
		label = p.cur.text
		end = p.cur.end
		if p.escapedWord("await") {
			p.noteEscapedAwait(p.cur.start)
		}
		p.next()
	}
	p.consumeSemi()
	return &BreakStmt{Sp: Span{Start: tok.start, End: end}, Label: label}
}

func (p *parser) parseContinue() *ContinueStmt {
	// Parse continue [label];.
	tok := p.expect(tokContinue)
	label := ""
	end := tok.end
	if p.cur.kind == tokIdent && !p.cur.lineBefore {
		label = p.cur.text
		end = p.cur.end
		if p.escapedWord("await") {
			p.noteEscapedAwait(p.cur.start)
		}
		p.next()
	}
	p.consumeSemi()
	return &ContinueStmt{Sp: Span{Start: tok.start, End: end}, Label: label}
}

func (p *parser) parseSwitch() *SwitchStmt {
	// Parse switch (disc) { case/default clauses... }.
	start := p.cur.start
	p.expect(tokSwitch)
	p.expect(tokLParen)
	disc := p.parseExpr(true)
	p.expect(tokRParen)
	p.expect(tokLBrace)

	// Parse the case clauses until the closing brace.
	p.inSwitch++
	var caseBuf [8]SwitchCase
	cases := caseBuf[:0]
	sawDefault := false
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF && p.err == nil {
		cStart := p.cur.start
		var test Expr
		if p.cur.kind == tokCase {
			p.next()
			test = p.parseExpr(true)
			p.expect(tokColon)
		} else if p.cur.kind == tokDefault {
			if sawDefault {
				p.fail("Multiple default clauses", p.cur.start)
				break
			}
			sawDefault = true
			p.next()
			p.expect(tokColon)
		} else {
			p.fail("Expected switch clause", p.cur.start)
			break
		}
		var consBuf [4]Stmt
		cons := consBuf[:0]
		for p.cur.kind != tokCase && p.cur.kind != tokDefault && p.cur.kind != tokRBrace && p.cur.kind != tokEOF && p.err == nil {
			p.using = usingNested
			st := p.parseStmt()
			if st != nil {
				cons = append(cons, st)
			}
		}
		cases = append(cases, SwitchCase{Sp: Span{Start: cStart, End: p.cur.start}, Test: test, Cons: p.arena.copyStmts(cons)})
	}

	// Close the switch and build the node.
	p.inSwitch--
	closeTok := p.expect(tokRBrace)
	return p.arena.switchStmt(SwitchStmt{Sp: Span{Start: start, End: closeTok.end}, Disc: disc, Cases: p.arena.copySwitchCases(cases)})
}

func (p *parser) parseTry() *TryStmt {
	// Parse try { ... } [catch [(param)] { ... }] [finally { ... }].
	start := p.cur.start
	p.expect(tokTry)
	block := p.parseBlock()
	var handler *CatchClause
	var finalBlock *BlockStmt
	if p.cur.kind == tokCatch {
		cStart := p.cur.start
		p.next()
		var param Pattern
		if p.cur.kind == tokLParen {
			p.next()
			param = p.parsePattern()
			if p.typescript && p.cur.kind == tokColon {
				p.next()
				p.skipTSType()
			}
			p.expect(tokRParen)
		}
		body := p.parseBlock()
		if body != nil {
			handler = p.arena.catchClause(CatchClause{Sp: Span{Start: cStart, End: body.Sp.End}, Param: param, Body: body})
		}
	}

	// Parse the optional finally block and require a handler or a finalizer.
	if p.cur.kind == tokFinally {
		p.next()
		finalBlock = p.parseBlock()
	}
	if handler == nil && finalBlock == nil {
		p.fail("Missing catch or finally clause", start)
		return nil
	}

	// Compute the end of the statement and build the node.
	end := block.Sp.End
	if finalBlock != nil {
		end = finalBlock.Sp.End
	} else if handler != nil {
		end = handler.Sp.End
	}
	return p.arena.tryStmt(TryStmt{Sp: Span{Start: start, End: end}, Block: block, Handler: handler, Final: finalBlock})
}

// --- Patterns ---

func (p *parser) parsePattern() Pattern {
	// Parse identifier, array destructuring, or object destructuring binding pattern.
	p.takeUndetermined()
	switch p.cur.kind {
	case tokLBracket:
		return p.parseArrayPattern()
	case tokLBrace:
		return p.parseObjectPattern()
	default:
		if p.escapedKeyword() {
			p.fail("Unexpected keyword '"+p.cur.text+"'", p.cur.start)
			return nil
		}
		tok := p.expectIdentName()
		p.checkBinding(tok.text, tok.start, p.strict)
		return p.arena.identPattern(IdentPattern{Sp: Span{Start: tok.start, End: tok.end}, Name: tok.text})
	}
}

func (p *parser) parseArrayPattern() *ArrayPattern {
	// Parse '[' elements with optional holes, defaults, and rest element ']'.
	open := p.expect(tokLBracket)
	var elemBuf [4]ArrayPatternElem
	elems := elemBuf[:0]
	for p.cur.kind != tokRBracket && p.cur.kind != tokEOF && p.err == nil {
		if p.cur.kind == tokComma {
			elems = append(elems, ArrayPatternElem{Sp: Span{Start: p.cur.start, End: p.cur.end}})
			p.next()
			continue
		}
		eStart := p.cur.start
		isRest := false
		if p.cur.kind == tokSpread {
			isRest = true
			p.next()
		}
		pat := p.parsePattern()
		if p.err != nil {
			return nil
		}
		var def Expr
		if isRest && p.cur.kind == tokAssign {
			p.failDefinite("A rest element cannot have an initializer", pat.Span().Start)
			return nil
		}
		if !isRest && p.cur.kind == tokAssign {
			p.next()
			def = p.parseAssignExpr(true)
		}
		elems = append(elems, ArrayPatternElem{Sp: Span{Start: eStart, End: p.cur.start}, Pattern: pat, Default: def, Rest: isRest})
		if isRest && p.cur.kind == tokComma {
			p.failRestComma("A rest element must be last in a destructuring pattern", eStart, tokRBracket)
			return nil
		}
		if isRest && p.cur.kind != tokRBracket {
			p.fail("Unexpected token", p.cur.start)
			return nil
		}
		if p.cur.kind == tokComma {
			p.next()
			continue
		}
		break
	}
	closeTok := p.expect(tokRBracket)
	return p.arena.arrayPattern(ArrayPattern{Sp: Span{Start: open.start, End: closeTok.end}, Elems: p.arena.copyArrayPatElems(elems)})
}

func (p *parser) parseObjectPattern() *ObjectPattern {
	// Parse '{' property bindings, shorthand bindings, defaults, and rest binding '}'.
	open := p.expect(tokLBrace)
	var propBuf [6]ObjectPatternProp
	props := propBuf[:0]
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF && p.err == nil {
		pStart := p.cur.start
		if p.cur.kind == tokSpread {
			p.next()
			pat := p.parsePattern()
			if p.err != nil {
				return nil
			}
			if _, ok := pat.(*IdentPattern); !ok {
				p.fail("Unexpected token", pat.Span().Start)
				return nil
			}
			if p.cur.kind == tokComma {
				p.failRestComma("A rest element must be last in a destructuring pattern", pStart, tokRBrace)
				return nil
			}
			if p.cur.kind != tokRBrace {
				p.fail("Unexpected token", p.cur.start)
				return nil
			}
			props = append(props, ObjectPatternProp{Sp: Span{Start: pStart, End: pat.Span().End}, Value: pat, Rest: true})
			continue
		}
		computed := false
		var keyExpr Expr
		var keyName string
		if p.cur.kind == tokLBracket {
			computed = true
			p.next()
			keyExpr = p.parseAssignExpr(true)
			p.expect(tokRBracket)
		} else {
			keyExpr, keyName = p.parsePropertyKey()
		}
		var val Pattern
		var def Expr
		if p.cur.kind == tokColon {
			p.next()
			val = p.parsePattern()
			if p.cur.kind == tokAssign {
				p.next()
				def = p.parseAssignExpr(true)
			}
		} else {
			if computed || keyName == "" {
				p.fail("Expected ':' in object pattern", p.cur.start)
				return nil
			}
			if p.escapedKeywordKey(keyName, keyExpr.Span()) {
				return nil
			}
			p.checkBinding(keyName, keyExpr.Span().Start, p.strict)
			val = p.arena.identPattern(IdentPattern{Sp: keyExpr.Span(), Name: keyName})
			if p.cur.kind == tokAssign {
				p.next()
				def = p.parseAssignExpr(true)
			}
		}
		props = append(props, ObjectPatternProp{
			Sp:       Span{Start: pStart, End: p.cur.start},
			Computed: computed,
			Key:      keyExpr,
			KeyName:  keyName,
			Value:    val,
			Default:  def,
		})
		if p.cur.kind == tokComma {
			p.next()
			continue
		}
		break
	}
	closeTok := p.expect(tokRBrace)
	return p.arena.objectPattern(ObjectPattern{Sp: Span{Start: open.start, End: closeTok.end}, Props: p.arena.copyObjPatProps(props)})
}

// --- Expressions ---

func (p *parser) parseExpr(allowIn bool) Expr {
	// Parse comma-separated sequence expression.
	first := p.parseAssignExpr(allowIn)
	if p.err != nil || p.cur.kind != tokComma {
		return first
	}
	exprs := []Expr{first}
	for p.cur.kind == tokComma && p.err == nil {
		p.next()
		exprs = append(exprs, p.parseAssignExpr(allowIn))
	}
	if p.err != nil {
		return nil
	}
	return &SeqExpr{Sp: Span{Start: first.Span().Start, End: exprs[len(exprs)-1].Span().End}, Exprs: exprs}
}

// parseParenInner parses a parenthesized expression's contents, refusing
// the trailing comma only an arrow's parameter list may have.
func (p *parser) parseParenInner() Expr {
	// A single expression needs no sequence.
	first := p.parseAssignExpr(true)
	if p.err != nil || p.cur.kind != tokComma {
		return first
	}

	// Gather the sequence, refusing a comma right before the paren.
	exprs := []Expr{first}
	for p.cur.kind == tokComma && p.err == nil {
		comma := p.next()
		if p.err != nil {
			// As after the open paren, oxc's rewound arrow attempt leaves
			// an undetermined # first.
			return nil
		}
		if p.cur.kind == tokRParen {
			p.fail("Parenthesized expressions may not have a trailing comma", comma.start)
			return nil
		}
		exprs = append(exprs, p.parseAssignExpr(true))
	}
	if p.err != nil {
		return nil
	}
	return &SeqExpr{Sp: Span{Start: first.Span().Start, End: exprs[len(exprs)-1].Span().End}, Exprs: exprs}
}

func (p *parser) parseAssignExpr(allowIn bool) Expr {
	// An operand begins here.
	p.takeUndetermined()

	// Bound the nesting depth of expression parsing.
	if !p.enter() {
		return nil
	}
	defer p.leave()

	// Handle yield / yield* inside generators.
	if p.yield && p.contextualKeyword("yield") {
		return p.parseYieldExpr(allowIn)
	}

	// Check for arrow function starting with single identifier, async, or parenthesized/generic params.
	if arrow := p.tryParseArrow(allowIn); arrow != nil {
		return arrow
	}
	if p.err != nil {
		return nil
	}

	// Parse the left side as a conditional expression.
	left := p.parseCondExpr(allowIn)
	if p.err != nil {
		return nil
	}

	// Parse right-associative assignment operators.
	if op, ok := assignOpText(p.cur.kind); ok {
		p.coverAssign(left, op)
		p.checkAssignTarget(left)
		if p.err != nil {
			return nil
		}
		p.next()
		right := p.parseAssignExpr(allowIn)
		if p.err != nil {
			return nil
		}
		return p.arena.assignExpr(AssignExpr{
			Sp:    Span{Start: left.Span().Start, End: right.Span().End},
			Op:    op,
			Left:  left,
			Right: right,
		})
	}
	return left
}

func assignOpText(k tokenKind) (string, bool) {
	switch k {
	case tokAssign:
		return "=", true
	case tokAddAssign:
		return "+=", true
	case tokSubAssign:
		return "-=", true
	case tokMulAssign:
		return "*=", true
	case tokDivAssign:
		return "/=", true
	case tokModAssign:
		return "%=", true
	case tokPowAssign:
		return "**=", true
	case tokShlAssign:
		return "<<=", true
	case tokShrAssign:
		return ">>=", true
	case tokUShrAssign:
		return ">>>=", true
	case tokAndAssign:
		return "&=", true
	case tokOrAssign:
		return "|=", true
	case tokXorAssign:
		return "^=", true
	case tokLogAndAssign:
		return "&&=", true
	case tokLogOrAssign:
		return "||=", true
	case tokNullishAssign:
		return "??=", true
	default:
		return "", false
	}
}

func (p *parser) tryParseArrow(allowIn bool) *ArrowExpr {
	// Reject tokens that cannot begin an arrow before saving parser state or lexing ahead.
	switch p.cur.kind {
	case tokIdent:
		if !p.cur.escaped && p.cur.text != "async" && !p.lex.mayFollowArrow() {
			return nil
		}
	case tokLParen:
	case tokLT:
		if !p.typescript {
			return nil
		}
	default:
		return nil
	}

	// Speculatively parse single-ident, parenthesized, or async arrow function headers.
	st := p.save()
	start := p.cur.start
	isAsync := false
	escAsync := p.escapedWord("async")
	if p.isContextual("async") || escAsync {
		p.next()
		if p.cur.lineBefore {
			p.restore(st)
			return nil
		}
		isAsync = true
	}

	// Optional TS generic parameter list on arrow function: <T>(x: T) => ...
	if p.typescript && p.cur.kind == tokLT {
		if !p.skipTypeArgsOrParams() {
			p.restore(st)
			return nil
		}
	}

	// Parse the arrow parameters: a bare identifier or a parenthesized list.
	var params []FuncParam
	if p.cur.kind == tokIdent {
		tok := p.next()
		if p.cur.kind != tokArrow || p.cur.lineBefore {
			p.restore(st)
			return nil
		}
		var one [1]FuncParam
		sp := Span{Start: tok.start, End: tok.end}
		one[0] = FuncParam{Sp: sp, Pattern: p.arena.identPattern(IdentPattern{Sp: sp, Name: tok.text})}
		params = p.arena.copyParams(one[:])
	} else if p.cur.kind == tokLParen {
		trial := arrowTrial{at: p.cur.start, strict: p.strict, yield: p.yield, newTarget: p.newTarget, fn: p.inFunc > 0, async: p.inAsync > 0}
		if _, failed := p.notArrows[trial]; failed {
			p.restore(st)
			return nil
		}
		p.arrowTries++
		params = p.parseParamList(false)
		p.arrowTries--
		if p.err != nil {
			if !p.definite {
				p.noteNotArrow(trial)
				p.restore(st)
			}
			return nil
		}
		if p.typescript && p.cur.kind == tokColon {
			p.next()
			p.skipTSType()
		}
		if p.cur.kind == tokArrow && p.cur.lineBefore {
			p.fail("Line terminator not permitted before arrow", p.cur.start)
			return nil
		}
		if p.cur.kind != tokArrow {
			p.noteNotArrow(trial)
			p.restore(st)
			return nil
		}
	} else {
		p.restore(st)
		return nil
	}

	// Commit to arrow function after seeing '=>'; its async may not be escaped.
	if escAsync {
		p.fail("Keywords cannot contain escape characters", start)
		return nil
	}
	p.expect(tokArrow)

	// The body has no yield context, which the parameters inherit.
	outerYield := p.yield
	p.yield = false
	defer func() { p.yield = outerYield }()

	// Parse the block or expression body; an expression body has no
	// directives, so its parameters are checked in the enclosing mode.
	var bodyStmt *BlockStmt
	var bodyExpr Expr
	var end uint32
	if p.cur.kind == tokLBrace {
		bodyStmt = p.parseFuncBody(funcCtx{params: params, isAsync: isAsync, unique: true, start: start})
		if bodyStmt != nil {
			end = bodyStmt.Sp.End
		}
	} else {
		p.inFunc++
		if isAsync {
			p.inAsync++
		}
		bodyExpr = p.parseAssignExpr(allowIn)
		if bodyExpr != nil {
			end = bodyExpr.Span().End
		}
		if isAsync {
			p.inAsync--
		}
		p.inFunc--
		if p.err == nil {
			p.checkParams(params, p.strict, 0, true, start)
		}
	}
	if p.err != nil {
		return nil
	}
	return p.arena.arrowExpr(ArrowExpr{
		Sp:       Span{Start: start, End: end},
		Params:   params,
		BodyStmt: bodyStmt,
		BodyExpr: bodyExpr,
		Async:    isAsync,
	})
}

// noteNotArrow records that trial failed, if an enclosing trial may rewind
// past it and read it again.
func (p *parser) noteNotArrow(trial arrowTrial) {
	if p.arrowTries == 0 {
		return
	}
	if p.notArrows == nil {
		p.notArrows = make(map[arrowTrial]struct{})
	}
	p.notArrows[trial] = struct{}{}
}

func (p *parser) parseYieldExpr(allowIn bool) *YieldExpr {
	// Parse yield [* expr].
	tok := p.next()
	delegate := false
	var arg Expr
	end := tok.end
	if !p.cur.lineBefore && p.cur.kind != tokSemi && p.cur.kind != tokRBrace &&
		p.cur.kind != tokRParen && p.cur.kind != tokRBracket && p.cur.kind != tokComma &&
		p.cur.kind != tokColon && p.cur.kind != tokEOF {
		if p.cur.kind == tokStar {
			delegate = true
			p.next()
		}
		arg = p.parseAssignExpr(allowIn)
		if arg != nil {
			end = arg.Span().End
		}
	}
	return &YieldExpr{Sp: Span{Start: tok.start, End: end}, Arg: arg, Delegate: delegate}
}

func (p *parser) parseCondExpr(allowIn bool) Expr {
	// Parse test ? cons : alt.
	test := p.parseBinaryExpr(allowIn, 1)
	if p.err != nil || p.cur.kind != tokQuestion {
		return test
	}
	p.next()
	cons := p.parseAssignExpr(true)
	p.expect(tokColon)
	alt := p.parseAssignExpr(allowIn)
	if p.err != nil {
		return nil
	}
	return p.arena.condExpr(CondExpr{Sp: Span{Start: test.Span().Start, End: alt.Span().End}, Test: test, Cons: cons, Alt: alt})
}

func binaryPrec(k tokenKind, allowIn bool) (int, string, bool) {
	switch k {
	case tokNullish:
		return 1, "??", false
	case tokPipePipe:
		return 2, "||", false
	case tokAmpAmp:
		return 3, "&&", false
	case tokPipe:
		return 4, "|", false
	case tokCaret:
		return 5, "^", false
	case tokAmp:
		return 6, "&", false
	case tokEq:
		return 7, "==", false
	case tokNe:
		return 7, "!=", false
	case tokStrictEq:
		return 7, "===", false
	case tokStrictNe:
		return 7, "!==", false
	case tokLT:
		return 8, "<", false
	case tokLE:
		return 8, "<=", false
	case tokGT:
		return 8, ">", false
	case tokGE:
		return 8, ">=", false
	case tokInstanceOf:
		return 8, "instanceof", false
	case tokIn:
		if !allowIn {
			return 0, "", false
		}
		return 8, "in", false
	case tokShl:
		return 9, "<<", false
	case tokShr:
		return 9, ">>", false
	case tokUShr:
		return 9, ">>>", false
	case tokPlus:
		return 10, "+", false
	case tokMinus:
		return 10, "-", false
	case tokStar:
		return 11, "*", false
	case tokSlash:
		return 11, "/", false
	case tokPercent:
		return 11, "%", false
	case tokStarStar:
		return 12, "**", true
	default:
		return 0, "", false
	}
}

func (p *parser) parseBinaryExpr(allowIn bool, minPrec int) Expr {
	// Parse binary and logical operators using precedence climbing, plus TS 'as'/'satisfies'.
	var left Expr
	if inPrec, _, _ := binaryPrec(tokIn, true); p.cur.kind == tokPrivateIdent && allowIn && minPrec <= inPrec {
		// A private name is an operand only as the left side of #x in o.
		left = p.privateName()
		if p.cur.kind != tokIn {
			p.fail("Unexpected token", p.cur.start)
		}
	} else {
		left = p.parseUnaryExpr()
	}
	if p.err != nil {
		return nil
	}
	for p.err == nil {
		// Handle TypeScript 'expr as Type' and 'expr satisfies Type'.
		if p.typescript && !p.cur.lineBefore && (p.isContextual("as") || p.isContextual("satisfies")) {
			p.next()
			p.skipTSType()
			continue
		}
		// JavaScript refuses them, as a recoverable error at the operand of
		// relational precedence they apply to, once oxc parses the type.
		if !p.typescript && !p.cur.lineBefore && (p.isContextual("as") || p.isContextual("satisfies")) {
			if relPrec, _, _ := binaryPrec(tokLT, true); relPrec < minPrec {
				break
			}
			satisfies := p.isContextual("satisfies")
			p.next()
			p.skipTSType()
			if p.err == nil {
				p.recoverAt(jsTSAssertionError(p.lex.src, satisfies, left.Span().Start))
			}
			continue
		}
		prec, op, rightAssoc := binaryPrec(p.cur.kind, allowIn)
		if prec < minPrec {
			break
		}
		// A unary or await operand left of ** needs parentheses.
		if op == "**" {
			if name := unaryOperator(left); name != "" {
				p.fail("A unary expression with the '"+name+"' operator cannot be used as the left operand of an exponentiation expression", left.Span().Start)
				return nil
			}
		}
		opAt := p.cur.start
		p.next()
		nextMin := prec + 1
		if rightAssoc {
			nextMin = prec
		}
		right := p.parseBinaryExpr(allowIn, nextMin)
		if p.err != nil {
			return nil
		}
		// ?? mixes with && or || only through parentheses; the failure
		// stands at the later of the two operators.
		if mixesNullish(op, left) {
			p.failNullishMix(opAt)
			return nil
		}
		if mixesNullish(op, right) {
			p.failNullishMix(nextTokenStart(p.lex.src, right.(*LogicalExpr).Left.Span().End))
			return nil
		}
		sp := Span{Start: left.Span().Start, End: right.Span().End}
		if op == "&&" || op == "||" || op == "??" {
			left = p.arena.logicalExpr(LogicalExpr{Sp: sp, Op: op, Left: left, Right: right})
		} else {
			left = p.arena.binaryExpr(BinaryExpr{Sp: sp, Op: op, Left: left, Right: right})
		}
	}
	return left
}

// failNullishMix records ?? mixed with && or || at the later operator.
func (p *parser) failNullishMix(at uint32) {
	p.fail("Logical expressions and coalesce expressions cannot be mixed. Wrap either by parentheses", at)
}

// unaryOperator names the operator of e when it is an unparenthesized unary
// or await expression, which may not be the base of **, else "".
func unaryOperator(e Expr) string {
	switch t := e.(type) {
	case *UnaryExpr:
		return t.Op
	case *AwaitExpr:
		return "await"
	}
	return ""
}

// mixesNullish reports whether operand e, unparenthesized, is a logical
// expression that op may not combine with: ?? beside && or ||.
func mixesNullish(op string, e Expr) bool {
	l, ok := e.(*LogicalExpr)
	if !ok || l.Op == op {
		return false
	}
	return op == "??" || l.Op == "??"
}

func (p *parser) parseUnaryExpr() Expr {
	// Parse prefix unary operators, await, prefix ++/--, and reject TS <Type>expr assertions.
	p.takeUndetermined()
	start := p.cur.start

	// Reject TypeScript angle-bracket type assertion '<Type>expr', except
	// in an ambient const's value, which is never lowered or run.
	if p.typescript && p.cur.kind == tokLT && p.inAmbient > 0 {
		p.next()
		p.skipTSType()
		if p.cur.kind != tokGT {
			p.fail(unexpectedToken(p.lex.src, p.cur.start), p.cur.start)
			return nil
		}
		p.next()
		return p.parseUnaryExpr()
	}
	if p.typescript && p.cur.kind == tokLT {
		p.failUnsupported("SyntaxError: Angle-bracket type assertions are not supported. Use 'as' instead.", start)
		return nil
	}

	// Parse await expression when allowed in current context, or reject top-level await in sync modules.
	// An escaped await is refused inside an async function. At the top
	// level it is a name, unless escapedAwaitOp reads it as the operator.
	if p.escapedWord("await") && p.allowAwaitOp() {
		if p.inFunc > 0 {
			p.failEscapedKeyword()
			return nil
		}
		p.noteEscapedAwait(start)
		if p.escapedAwaitOp(start) {
			p.next()
			arg := p.parseUnaryExpr()
			if p.err != nil {
				return nil
			}
			p.escAwait.awaitExpr = true
			return &AwaitExpr{Sp: Span{Start: start, End: arg.Span().End}, Arg: arg}
		}
	}
	if p.isContextual("await") && !p.looksLikeAwaitExpr() && p.allowAwaitOp() && p.awaitRef == 0 {
		st := p.save()
		p.next()
		at := p.cur.start
		p.restore(st)
		p.awaitRef = at + 1
	}
	if p.isContextual("await") && p.looksLikeAwaitExpr() {
		if p.inFunc == 0 && p.syncModule {
			off := start
			p.err = &CompileError{
				Kind:    DiagnosticParseError,
				Message: "SyntaxError: Top-level `await` is not supported in synchronous modules.",
				Offset:  &off,
			}
			return nil
		}
		if p.allowAwaitOp() {
			p.next()
			arg := p.parseUnaryExpr()
			if p.err != nil {
				return nil
			}
			if p.inFunc == 0 {
				p.escAwait.awaitExpr = true
			}
			return &AwaitExpr{Sp: Span{Start: start, End: arg.Span().End}, Arg: arg}
		}
	}

	// Parse prefix unary operators, update operators and postfix expressions.
	switch p.cur.kind {
	case tokDelete, tokVoid, tokTypeof, tokPlus, tokMinus, tokTilde, tokBang:
		op := unaryOpText(p.cur.kind)
		p.next()
		arg := p.parseUnaryExpr()
		if p.err != nil {
			return nil
		}
		// No code deletes a private member, in an optional chain or not.
		target := unwrapParens(arg)
		if ch, ok := target.(*ChainExpr); ok {
			target = unwrapParens(ch.Expr)
		}
		if m, ok := target.(*MemberExpr); ok && op == "delete" {
			if _, priv := m.Property.(*PrivateNameExpr); priv {
				p.fail("Private fields can not be deleted", start)
				return nil
			}
		}
		// Strict code deletes no plain name.
		if _, ok := unwrapParens(arg).(*IdentExpr); ok && op == "delete" && p.strict {
			p.fail("Deleting local variable in strict mode", start)
			return nil
		}
		return p.arena.unaryExpr(UnaryExpr{Sp: Span{Start: start, End: arg.Span().End}, Op: op, Arg: arg})
	case tokPlusPlus, tokMinusMinus:
		op := "++"
		if p.cur.kind == tokMinusMinus {
			op = "--"
		}
		p.next()
		arg := p.parseUnaryExpr()
		if p.err != nil {
			return nil
		}
		p.coverTarget(arg, true)
		p.checkAssignTarget(arg)
		if p.err != nil {
			return nil
		}
		return p.arena.updateExpr(UpdateExpr{Sp: Span{Start: start, End: arg.Span().End}, Op: op, Prefix: true, Arg: arg})
	}

	return p.parseUpdateExpr()
}

// looksLikeAwaitExpr reports whether the await at the current token starts an
// await expression rather than naming a binding. Where await is the operator,
// as oxc's module parser reads it for psychoscript, a following + - / or /=
// begins the operand: a unary operator or a regular expression.
func (p *parser) looksLikeAwaitExpr() bool {
	// Peek at the token after await.
	st := p.save()
	p.next()
	k := p.cur.kind
	lexEnd := k == tokEOF && p.lex.err != nil
	p.restore(st)

	// Classify it: a token that cannot begin an operand makes await a name.
	// An end a lexer error makes is where oxc's module parse fails on the
	// operand, taking the lexer's error as set_unexpected does.
	if lexEnd {
		return p.allowAwaitOp()
	}
	switch k {
	case tokPlus, tokMinus, tokSlash, tokDivAssign:
		return p.allowAwaitOp()
	case tokEOF, tokSemi, tokComma, tokRParen, tokRBracket, tokRBrace, tokColon,
		tokAssign, tokAddAssign, tokSubAssign, tokMulAssign,
		tokStar, tokPercent, tokEq, tokNe, tokStrictEq, tokStrictNe,
		tokLT, tokLE, tokGT, tokGE, tokAmpAmp, tokPipePipe, tokNullish, tokQuestion, tokDot, tokOptChain:
		return false
	default:
		return true
	}
}

func unaryOpText(k tokenKind) string {
	switch k {
	case tokDelete:
		return "delete"
	case tokVoid:
		return "void"
	case tokTypeof:
		return "typeof"
	case tokPlus:
		return "+"
	case tokMinus:
		return "-"
	case tokTilde:
		return "~"
	case tokBang:
		return "!"
	default:
		return ""
	}
}

func (p *parser) parseUpdateExpr() Expr {
	// Parse left-hand side expression followed by optional postfix ++/--, or TS non-null '!'.
	expr := p.parseLeftHandSideExpr()
	if p.err != nil {
		return nil
	}
	if p.typescript && p.cur.kind == tokBang && !p.cur.lineBefore {
		p.next()
	}
	if !p.cur.lineBefore && (p.cur.kind == tokPlusPlus || p.cur.kind == tokMinusMinus) {
		op := "++"
		if p.cur.kind == tokMinusMinus {
			op = "--"
		}
		p.coverTarget(expr, true)
		p.checkAssignTarget(expr)
		if p.err != nil {
			return nil
		}
		tok := p.next()
		return p.arena.updateExpr(UpdateExpr{Sp: Span{Start: expr.Span().Start, End: tok.end}, Op: op, Prefix: false, Arg: expr})
	}
	return expr
}

// parseDecorators reads JavaScript decorators as oxc does, each `@` and a
// left-hand side without a computed member, and records the first offset
// for compileAs to refuse after the parse. It reports whether the parse
// may go on.
func (p *parser) parseDecorators() bool {
	for p.cur.kind == tokAt && p.err == nil {
		if p.decoratorAt == nil {
			at := p.cur.start
			p.decoratorAt = &at
		}
		p.next()
		p.decoratorLHS = true
		e := p.parseLeftHandSideExpr()
		p.decoratorLHS = false
		if _, chain := e.(*ChainExpr); chain {
			p.fail("Expression must be enclosed in parentheses to be used as a decorator", e.Span().Start)
		}
	}
	return p.err == nil
}

func (p *parser) parseLeftHandSideExpr() Expr {
	// Parse new expressions, primary expressions, member accesses, calls, optional chains, and tagged templates.
	noIndex := p.decoratorLHS
	p.decoratorLHS = false

	// Read the head, then its member, call and template continuations.
	var expr Expr
	if p.cur.kind == tokNew {
		expr = p.parseNewExpr()
	} else {
		expr = p.parsePrimaryExpr()
	}
	if p.err != nil {
		return nil
	}
	hasOpt := false
	for p.err == nil {
		if noIndex && p.cur.kind == tokLBracket {
			break
		}
		switch p.cur.kind {
		case tokDot:
			p.next()
			if p.cur.kind == tokPrivateIdent {
				expr = p.privateMember(expr, false)
				continue
			}
			prop := p.expectPropName()
			expr = p.arena.memberExpr(MemberExpr{Sp: Span{Start: expr.Span().Start, End: prop.end},
				Object: expr, Property: p.arena.identExpr(IdentExpr{Sp: Span{Start: prop.start, End: prop.end}, Name: prop.text})})
		case tokOptChain:
			hasOpt = true
			opt := p.next()
			if p.cur.kind == tokLBracket {
				p.next()
				idx := p.parseExpr(true)
				closeTok := p.expect(tokRBracket)
				expr = p.arena.memberExpr(MemberExpr{Sp: Span{Start: expr.Span().Start, End: closeTok.end}, Object: expr, Property: idx, Computed: true, Optional: true})
			} else if p.cur.kind == tokLParen {
				args, end := p.parseCallArgs()
				expr = p.arena.callExpr(CallExpr{Sp: Span{Start: expr.Span().Start, End: end}, Callee: expr, Args: args, Optional: true})
			} else if p.cur.kind == tokPrivateIdent {
				expr = p.privateMember(expr, true)
			} else if p.cur.kind == tokNoSubTemplate || p.cur.kind == tokTemplateHead {
				p.fail("Optional chaining cannot appear in the tag of tagged template expressions", p.cur.start)
				return nil
			} else if p.cur.kind != tokIdent && p.cur.kind < tokBreak {
				// oxc reads nothing it can use after `?.` and names the `?.`.
				p.fail("Identifier expected after '?.'", opt.start)
				return nil
			} else {
				prop := p.expectPropName()
				expr = p.arena.memberExpr(MemberExpr{Sp: Span{Start: expr.Span().Start, End: prop.end},
					Object: expr, Property: p.arena.identExpr(IdentExpr{Sp: Span{Start: prop.start, End: prop.end}, Name: prop.text}), Optional: true})
			}
		case tokLBracket:
			p.next()
			idx := p.parseExpr(true)
			closeTok := p.expect(tokRBracket)
			expr = p.arena.memberExpr(MemberExpr{Sp: Span{Start: expr.Span().Start, End: closeTok.end}, Object: expr, Property: idx, Computed: true})
		case tokLParen:
			args, end := p.parseCallArgs()
			expr = p.arena.callExpr(CallExpr{Sp: Span{Start: expr.Span().Start, End: end}, Callee: expr, Args: args})
		case tokNoSubTemplate, tokTemplateHead:
			if hasOpt {
				p.fail("Optional chaining cannot appear in the tag of tagged template expressions", p.cur.start)
				return nil
			}
			tpl := p.parseTemplateLiteral(true)
			if p.err != nil {
				return nil
			}
			expr = p.arena.taggedTemplateExpr(TaggedTemplateExpr{Sp: Span{Start: expr.Span().Start, End: tpl.Sp.End}, Tag: expr, Quasi: tpl})
		case tokBang:
			if p.typescript && !p.cur.lineBefore {
				p.next()
				continue
			}
			goto done
		case tokLT:
			// Handle TypeScript generic call type arguments: fn<T>(x).
			if p.typescript {
				st := p.save()
				if p.skipTypeArgsOrParams() && p.typeArgsEndExpr() {
					continue
				}
				p.restore(st)
			}
			goto done
		default:
			goto done
		}
	}
done:
	if p.err != nil {
		return nil
	}
	if hasOpt {
		return p.arena.chainExpr(ChainExpr{Sp: expr.Span(), Expr: expr})
	}
	return expr
}

// typeArgsEndExpr reports whether the token after a type argument list
// keeps it one, as TypeScript's canFollowTypeArgumentsInExpression decides:
// a call's parenthesis or template makes fn<T>(x), < > + - read the < as an
// operator, and otherwise a line break, a binary operator or a token that
// cannot start an expression makes an instantiation expression fn<T>, whose
// type arguments are erased.
func (p *parser) typeArgsEndExpr() bool {
	switch p.cur.kind {
	case tokLParen, tokNoSubTemplate, tokTemplateHead:
		return true
	case tokLT, tokGT, tokPlus, tokMinus:
		return false
	case tokSemi, tokRParen, tokRBracket, tokRBrace, tokComma, tokColon, tokAssign, tokQuestion, tokEOF:
		return true
	}
	if p.cur.lineBefore {
		return true
	}
	prec, _, _ := binaryPrec(p.cur.kind, true)
	return prec > 0
}

func (p *parser) parseNewExpr() Expr {
	// Parse new.target or new Callee[(args)].
	tok := p.expect(tokNew)
	if p.cur.kind == tokDot {
		p.next()
		if p.cur.kind != tokIdent && p.cur.kind < tokBreak {
			p.fail("The only valid meta property for new is 'new.target'", p.cur.start)
			return nil
		}
		if p.escapedWord("target") {
			p.failEscapedKeyword()
			return nil
		}
		prop := p.expectPropName()
		if prop.text != "target" {
			p.fail("The only valid meta property for new is 'new.target'", prop.start)
			return nil
		}
		if !p.newTarget {
			p.recoverAt(parseErrorAt("'new.target' can only be used in functions and class static block", tok.start))
		}
		return &MetaPropExpr{Sp: Span{Start: tok.start, End: prop.end}, Meta: "new", Prop: prop.text}
	}
	var callee Expr
	switch p.cur.kind {
	case tokNew:
		callee = p.parseNewExpr()
	case tokImport:
		p.fail("Cannot use new with dynamic import", p.cur.start)
	default:
		callee = p.parsePrimaryExpr()
	}
	if p.err != nil {
		return nil
	}
	for p.err == nil {
		if p.cur.kind == tokDot {
			p.next()
			if p.cur.kind == tokPrivateIdent {
				callee = p.privateMember(callee, false)
				continue
			}
			prop := p.expectPropName()
			callee = p.arena.memberExpr(MemberExpr{Sp: Span{Start: callee.Span().Start, End: prop.end},
				Object: callee, Property: p.arena.identExpr(IdentExpr{Sp: Span{Start: prop.start, End: prop.end}, Name: prop.text})})
		} else if p.cur.kind == tokLBracket {
			p.next()
			idx := p.parseExpr(true)
			closeTok := p.expect(tokRBracket)
			callee = p.arena.memberExpr(MemberExpr{Sp: Span{Start: callee.Span().Start, End: closeTok.end}, Object: callee, Property: idx, Computed: true})
		} else if p.typescript && p.cur.kind == tokLT {
			st := p.save()
			if !p.skipTypeArgsOrParams() {
				p.restore(st)
				break
			}
		} else {
			break
		}
	}
	if p.err != nil {
		return nil
	}

	// Parse the optional argument list and build the node; an optional
	// chain may not end the callee.
	if p.cur.kind == tokOptChain {
		p.fail("Optional chaining cannot appear in the callee of new expressions", p.cur.start)
		return nil
	}
	var args []Expr
	end := callee.Span().End
	if p.cur.kind == tokLParen {
		args, end = p.parseCallArgs()
	}

	// No code constructs super itself; the reference refuses it once the
	// arguments parse.
	if _, isSuper := callee.(*SuperExpr); isSuper && p.err == nil {
		p.fail("'new super()' is not allowed", callee.Span().Start)
		return nil
	}
	return p.arena.newExpr(NewExpr{Sp: Span{Start: tok.start, End: end}, Callee: callee, Args: args})
}

func (p *parser) parseCallArgs() ([]Expr, uint32) {
	// Parse '(' [arg (',' arg)*] ')' supporting spread arguments.
	p.expect(tokLParen)
	var argBuf [8]Expr
	args := argBuf[:0]
	for p.cur.kind != tokRParen && p.cur.kind != tokEOF && p.err == nil {
		if p.cur.kind == tokSpread {
			sStart := p.cur.start
			p.next()
			arg := p.parseAssignExpr(true)
			if p.err != nil {
				return nil, 0
			}
			args = append(args, p.arena.spreadExpr(SpreadExpr{Sp: Span{Start: sStart, End: arg.Span().End}, Arg: arg}))
		} else {
			arg := p.parseAssignExpr(true)
			if p.err != nil {
				return nil, 0
			}
			args = append(args, arg)
		}
		if p.cur.kind == tokComma {
			p.next()
			continue
		}
		break
	}
	closeTok := p.expect(tokRParen)
	return p.arena.copyExprs(args), closeTok.end
}

// takeUndetermined takes an undetermined # out of lexer order when it stands
// where an operand, binding, property name or template substitution begins:
// oxc's parser fails on that token itself and reports the lexer's error after
// the parser errors before it, such as an await binding. After an operand or
// inside a parenthesis or class body, oxc fails elsewhere or rewinds, and the
// error stays first. A lexer error that ended the input, such as an
// unterminated comment, is taken the same way.
func (p *parser) takeUndetermined() {
	if p.cur.kind != tokEOF {
		return
	}
	if p.lex.recovered != nil && p.lex.recovered == p.lex.undetermined {
		p.lex.recovered = nil
	}
	if p.err != nil && p.err == p.lexErr && p.lexFate == lexUnfailed {
		p.lexFate = lexPopped
	}
}

func (p *parser) parsePrimaryExpr() Expr {
	// Parse literal, identifier, grouping, array, object, function, class, template, or regex.
	// oxc names an escaped in or instanceof where a reference belongs.
	if p.escapedKeyword() && (p.cur.kind == tokIn || p.cur.kind == tokInstanceOf) {
		p.failEscapedKeyword()
		return nil
	}
	p.takeUndetermined()
	switch p.cur.kind {
	case tokIdent:
		if p.escapedWord("async") {
			st := p.save()
			p.next()
			isFunc := p.cur.kind == tokFunction && !p.cur.lineBefore
			p.restore(st)
			if isFunc {
				p.failEscapedKeyword()
				return nil
			}
		}
		if p.isContextual("async") {
			st := p.save()
			p.next()
			if p.cur.kind == tokFunction && !p.cur.lineBefore {
				fe := p.parseFuncExpr(true)
				if fe == nil {
					return nil
				}
				fe.Sp.Start = st.cur.start
				return fe
			}
			p.restore(st)
		}
		tok := p.next()
		p.checkIdentRef(tok.text, tok.start)
		return p.arena.identExpr(IdentExpr{Sp: Span{Start: tok.start, End: tok.end}, Name: tok.text})
	case tokThis:
		tok := p.next()
		return p.arena.thisExpr(ThisExpr{Sp: Span{Start: tok.start, End: tok.end}})
	case tokSuper:
		// super stands only before a property access or arguments; the
		// reference's parser refuses it at once, before any later error.
		tok := p.next()
		if p.cur.kind != tokDot && p.cur.kind != tokLBracket && p.cur.kind != tokLParen {
			p.fail("'super' can only be used with function calls or in property accesses", tok.start)
			return nil
		}
		return p.arena.superExpr(SuperExpr{Sp: Span{Start: tok.start, End: tok.end}})
	case tokNull:
		tok := p.next()
		return p.arena.nullLit(NullLit{Sp: Span{Start: tok.start, End: tok.end}})
	case tokTrue:
		tok := p.next()
		return p.arena.boolLit(BoolLit{Sp: Span{Start: tok.start, End: tok.end}, Val: true})
	case tokFalse:
		tok := p.next()
		return p.arena.boolLit(BoolLit{Sp: Span{Start: tok.start, End: tok.end}, Val: false})
	case tokNumber:
		tok := p.next()
		return p.arena.numLit(NumLit{Sp: Span{Start: tok.start, End: tok.end}, Val: tok.num, Raw: tok.raw})
	case tokBigInt:
		tok := p.next()
		return &BigIntLit{Sp: Span{Start: tok.start, End: tok.end}, Val: tok.bigInt, Raw: tok.raw}
	case tokString:
		tok := p.next()
		return p.arena.strLit(StrLit{Sp: Span{Start: tok.start, End: tok.end}, Val: tok.text})
	case tokNoSubTemplate, tokTemplateHead:
		// Only a tagged template may have an invalid escape.
		return p.parseTemplateLiteral(false)
	case tokSlash, tokDivAssign:
		return p.parseRegExpLiteral()
	case tokLParen:
		open := p.next()
		// oxc rewinds its arrow attempt past an undetermined # here and
		// leaves the lexer's error first.
		if p.err != nil {
			return nil
		}
		inner := p.parseParenInner()
		closeTok := p.expect(tokRParen)
		return p.arena.parenExpr(ParenExpr{Sp: Span{Start: open.start, End: closeTok.end}, Expr: inner})
	case tokLBracket:
		return p.parseArrayLiteral()
	case tokLBrace:
		return p.parseObjectLiteral()
	case tokFunction:
		return p.parseFuncExpr(false)
	case tokClass:
		return p.parseClassExpr()
	case tokAt:
		// Only a class expression may follow decorators.
		if p.typescript || !p.parseDecorators() || p.cur.kind != tokClass {
			p.fail("Unexpected token", p.cur.start)
			return nil
		}
		return p.parseClassExpr()
	case tokImport:
		return p.parseImportCall()
	default:
		p.fail("Unexpected token", p.cur.start)
		return nil
	}
}

// parseImportCall parses a dynamic import(specifier[, options][,])
// expression; import.meta fails, since a program is not a module. A phased
// import.defer(...) or import.source(...) call is read as oxc reads it, an
// escaped word being a recoverable error, and psychoscript compiles it as an
// import call.
func (p *parser) parseImportCall() Expr {
	// Read a meta property or a phase.
	tok := p.next()
	if p.cur.kind == tokDot {
		p.next()
		switch {
		case p.cur.kind == tokIdent && (p.cur.text == "defer" || p.cur.text == "source"):
			if p.cur.escaped {
				p.recoverAt(parseErrorAt(escapedKeywordMessage, p.cur.start))
			}
			p.next()
		case p.cur.kind != tokIdent || p.cur.text != "meta":
			p.fail("The only valid meta property for import is 'import.meta'", p.cur.start)
			return nil
		default:
			prop := p.next()
			return &MetaPropExpr{Sp: Span{Start: tok.start, End: prop.end}, Meta: "import", Prop: "meta"}
		}
	}

	// Reject a spread and an empty argument list.
	p.expect(tokLParen)
	if p.cur.kind == tokSpread || p.cur.kind == tokRParen {
		p.fail("Unexpected token", p.cur.start)
		return nil
	}

	// Parse the specifier and an optional options argument, each of which may
	// be followed by a comma.
	call := &ImportCallExpr{Source: p.parseAssignExpr(true)}
	if p.err == nil && p.cur.kind == tokComma {
		p.next()
		if p.cur.kind != tokRParen {
			call.Options = p.parseAssignExpr(true)
			if p.err == nil && p.cur.kind == tokComma {
				p.next()
			}
		}
	}
	closeTok := p.expect(tokRParen)
	if p.err != nil {
		return nil
	}
	call.Sp = Span{Start: tok.start, End: closeTok.end}
	return call
}

func (p *parser) parseRegExpLiteral() *RegExpLit {
	// Re-lex from '/' as a regular expression literal.
	start := p.cur.start
	pat, flags, end, ok := p.lex.scanRegExp(int(start))
	if !ok {
		p.err, p.lexErr = p.lex.err, p.lex.err
		return nil
	}

	// A literal with bad flags or an early error in its pattern is a syntax
	// error, located as acorn does just after the opening slash.
	if err := regex.CheckLiteral(pat, flags); err != nil {
		msg := "Invalid regular expression flag"
		if err != regex.ErrInvalidFlags {
			msg = "Invalid regular expression: /" + pat + "/: " + acornRegexReason(err.Error())
		}
		p.fail(msg, start+1)
		return nil
	}
	p.next()
	return &RegExpLit{Sp: Span{Start: start, End: end}, Pattern: pat, Flags: flags}
}

// acornRegexReason rewords a regular expression syntax message as acorn
// reports it, which psychoscript's literal errors follow.
func acornRegexReason(msg string) string {
	switch msg {
	case "missing )":
		return "Unterminated group"
	case "unmatched parentheses":
		return "Unmatched ')'"
	case "nothing to repeat":
		return "Nothing to repeat"
	case "range out of order in character class":
		return "Range out of order in character class"
	case "missing terminating ] for character class":
		return "Unterminated character class"
	case "duplicate group specifier name":
		return "Duplicate capture group name"
	case "invalid group specifier name":
		return "Invalid capture group name"
	case "invalid property expression":
		return "Invalid property name"
	case "invalid \\k<> named backreference":
		return "Invalid named capture referenced"
	case "invalid escaped character for Unicode pattern":
		return "Invalid escape"
	case "invalid Unicode \\u escape":
		return "Invalid unicode escape"
	case "invalid class set character", "invalid operation in class set":
		return "Invalid character in character class"
	case "invalid range in character class for Unicode pattern":
		return "Invalid character class"
	case "unmatched ] or } bracket for Unicode pattern":
		return "Lone quantifier brackets"
	case "incomplete {} quantifier for Unicode pattern":
		return "Incomplete quantifier"
	case "negated class set may contain strings":
		return "Negated character class may contain strings"
	case "unrecognized character after (?":
		return "Invalid group"
	case "invalid regular expression modifier":
		return "Invalid regular expression modifiers"
	}
	return msg
}

func (p *parser) parseTemplateLiteral(tagged bool) *TemplateExpr {
	// Parse a no-substitution template literal directly into the arena when untagged.
	start := p.cur.start
	if p.cur.kind == tokNoSubTemplate {
		tok := p.next()
		if !tagged {
			if !tok.validCook {
				p.fail("Bad escape sequence in untagged template literal", tok.badEsc)
				return nil
			}
			var qBuf [1]string
			qBuf[0] = tok.text
			return p.arena.templateExpr(TemplateExpr{
				Sp:     Span{Start: start, End: tok.end},
				Quasis: p.arena.copyStrings(qBuf[:]),
			})
		}
		qr := []string{tok.text, tok.raw}
		return p.arena.templateExpr(TemplateExpr{
			Sp:          Span{Start: start, End: tok.end},
			Quasis:      qr[:1:1],
			QuasisValid: []bool{tok.validCook},
			RawQuasis:   qr[1:2:2],
			badEsc:      tok.badEsc,
		})
	}

	// A substitution begins after the head.
	head := p.next()
	p.takeUndetermined()

	// Collect cooked quasis and expressions into stack-backed buffers.
	var qBuf [8]string
	var eBuf [8]Expr
	quasis := append(qBuf[:0], head.text)
	exprs := eBuf[:0]

	// Track per-quasi validity and raw text for tagged templates and escape checks.
	var vBuf [8]bool
	var rBuf [8]string
	valid, raws := vBuf[:0], rBuf[:0]
	if tagged {
		valid = append(valid, head.validCook)
		raws = append(raws, head.raw)
	}
	badEsc, hasBadEsc := head.badEsc, !head.validCook

	// Parse each interpolated expression followed by its continuation quasi.
	for p.err == nil {
		expr := p.parseExpr(true)
		if p.err != nil {
			return nil
		}
		exprs = append(exprs, expr)
		if p.cur.kind != tokRBrace {
			p.fail("Unterminated template expression", p.cur.start)
			return nil
		}
		// Re-scan continuation starting from the closing '}'.
		braceStart := int(p.cur.start)
		p.lex.pos = braceStart
		cont := p.lex.scanTemplate(braceStart, false, false)
		if p.lex.err != nil {
			p.err, p.lexErr = p.lex.err, p.lex.err
			return nil
		}
		quasis = append(quasis, cont.text)
		if tagged {
			valid = append(valid, cont.validCook)
			raws = append(raws, cont.raw)
		}
		if !cont.validCook {
			if !hasBadEsc {
				badEsc = cont.badEsc
			}
			hasBadEsc = true
		}
		p.next()
		if cont.kind == tokTemplateTail {
			if !tagged {
				if hasBadEsc {
					p.fail("Bad escape sequence in untagged template literal", badEsc)
					return nil
				}
				return p.arena.templateExpr(TemplateExpr{
					Sp:     Span{Start: start, End: cont.end},
					Quasis: p.arena.copyStrings(quasis),
					Exprs:  p.arena.copyExprs(exprs),
				})
			}
			n := len(quasis)
			qr := make([]string, 2*n)
			copy(qr[:n], quasis)
			copy(qr[n:], raws)
			vOut := make([]bool, n)
			copy(vOut, valid)
			return p.arena.templateExpr(TemplateExpr{
				Sp:          Span{Start: start, End: cont.end},
				Quasis:      qr[:n:n],
				QuasisValid: vOut,
				RawQuasis:   qr[n : 2*n : 2*n],
				Exprs:       p.arena.copyExprs(exprs),
				badEsc:      badEsc,
			})
		}
	}
	return nil
}

func (p *parser) parseArrayLiteral() *ArrayExpr {
	// Parse '[' elements with holes and spread elements ']'.
	open := p.expect(tokLBracket)
	base := len(p.exprScratch)
	var spreadComma *SpreadComma
	for p.cur.kind != tokRBracket && p.cur.kind != tokEOF && p.err == nil {
		if p.cur.kind == tokComma {
			p.exprScratch = append(p.exprScratch, nil)
			p.next()
			continue
		}
		if p.cur.kind == tokSpread {
			sStart := p.cur.start
			p.next()
			arg := p.parseAssignExpr(true)
			if p.err != nil {
				p.exprScratch = p.exprScratch[:base]
				return nil
			}
			p.exprScratch = append(p.exprScratch, p.arena.spreadExpr(SpreadExpr{Sp: Span{Start: sStart, End: arg.Span().End}, Arg: arg}))
			if spreadComma == nil && p.cur.kind == tokComma {
				spreadComma = p.spreadComma(sStart, ']')
			}
		} else {
			el := p.parseAssignExpr(true)
			if p.err != nil {
				p.exprScratch = p.exprScratch[:base]
				return nil
			}
			p.exprScratch = append(p.exprScratch, el)
		}
		if p.cur.kind == tokComma {
			p.next()
			continue
		}
		break
	}
	closeTok := p.expect(tokRBracket)
	elems := p.arena.copyExprs(p.exprScratch[base:])
	p.exprScratch = p.exprScratch[:base]
	return p.arena.arrayExpr(ArrayExpr{Sp: Span{Start: open.start, End: closeTok.end}, Elems: elems, SpreadComma: spreadComma})
}

// spreadComma places the comma at the current token after the spread at
// spread, noting whether closer follows it.
func (p *parser) spreadComma(spread uint32, closer byte) *SpreadComma {
	next := nextTokenStart(p.lex.src, p.cur.end)
	trailing := int(next) < len(p.lex.src) && p.lex.src[next] == closer
	return p.arena.spreadComma(SpreadComma{Spread: spread, Comma: p.cur.start, Trailing: trailing})
}

func (p *parser) parseObjectLiteral() *ObjectExpr {
	// Parse '{' properties, shorthand, methods, accessors, and spread '}'.
	open := p.expect(tokLBrace)
	var propBuf [8]ObjProp
	props := propBuf[:0]
	var spreadComma *SpreadComma
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF && p.err == nil {
		pStart := p.cur.start
		if p.cur.kind == tokSpread {
			p.next()
			arg := p.parseAssignExpr(true)
			if p.err != nil {
				return nil
			}
			props = append(props, ObjProp{Sp: Span{Start: pStart, End: arg.Span().End}, Kind: ObjPropSpread, Value: arg})
			if p.cur.kind == tokComma {
				if spreadComma == nil {
					spreadComma = p.spreadComma(pStart, '}')
				}
				p.next()
			}
			continue
		}
		isAsync := false
		isGen := false
		propKind := ObjPropInit
		if p.isContextual("async") {
			st := p.save()
			p.next()
			if !p.cur.lineBefore && p.cur.kind != tokColon && p.cur.kind != tokComma && p.cur.kind != tokRBrace && p.cur.kind != tokLParen {
				isAsync = true
			} else {
				p.restore(st)
			}
		}
		if p.cur.kind == tokStar {
			isGen = true
			p.next()
		}
		if !isAsync && !isGen && (p.isContextual("get") || p.isContextual("set")) {
			st := p.save()
			w := p.cur.text
			p.next()
			if p.cur.kind != tokColon && p.cur.kind != tokComma && p.cur.kind != tokRBrace && p.cur.kind != tokLParen && p.cur.kind != tokAssign {
				if w == "get" {
					propKind = ObjPropGet
				} else {
					propKind = ObjPropSet
				}
			} else {
				p.restore(st)
			}
		}
		computed := false
		var keyExpr Expr
		var keyName string
		if p.cur.kind == tokLBracket {
			computed = true
			p.next()
			keyExpr = p.parseAssignExpr(true)
			p.expect(tokRBracket)
		} else {
			keyExpr, keyName = p.parsePropertyKey()
		}
		if p.cur.kind == tokLParen || isAsync || isGen || propKind == ObjPropGet || propKind == ObjPropSet {
			if propKind == ObjPropInit {
				propKind = ObjPropMethod
			}
			paramsAt := p.cur.start
			restoreFunction := p.enterFunction(isGen)
			params := p.parseParamList(false)
			if p.typescript && p.cur.kind == tokColon {
				p.next()
				p.skipTSType()
			}
			body := p.parseFuncBody(funcCtx{params: params, isAsync: isAsync, isGen: isGen, unique: true, start: paramsAt, bodyless: true})
			restoreFunction()
			if p.err != nil {
				return nil
			}
			if propKind == ObjPropGet || propKind == ObjPropSet {
				p.checkAccessor(propKind == ObjPropGet, params, paramsAt)
			}
			fn := p.arena.funcExpr(FuncExpr{Sp: Span{Start: pStart, End: body.Sp.End}, Name: keyName, Params: params, Body: body,
				Async: isAsync, Generator: isGen, Method: true, ParamsAt: paramsAt})
			props = append(props, ObjProp{Sp: Span{Start: pStart, End: body.Sp.End}, Kind: propKind, Computed: computed, Key: keyExpr, KeyName: keyName, Value: fn})
		} else if p.cur.kind == tokColon {
			p.next()
			val := p.parseAssignExpr(true)
			if p.err != nil {
				return nil
			}
			props = append(props, ObjProp{Sp: Span{Start: pStart, End: val.Span().End},
				Kind: ObjPropInit, Computed: computed, Key: keyExpr, KeyName: keyName, Value: val})
		} else {
			// Shorthand property or cover initialized name (for destructuring assignment).
			if computed || keyName == "" {
				p.fail("Expected ':' in object literal", p.cur.start)
				return nil
			}
			ks := keyExpr.Span()
			if p.escapedKeywordKey(keyName, ks) {
				return nil
			}
			p.checkIdentRef(keyName, ks.Start)
			var val Expr = p.arena.identExpr(IdentExpr{Sp: ks, Name: keyName})
			if p.cur.kind == tokAssign {
				p.next()
				def := p.parseAssignExpr(true)
				if p.err != nil {
					return nil
				}
				val = p.arena.assignExpr(AssignExpr{Sp: Span{Start: pStart, End: def.Span().End}, Op: "=", Left: val, Right: def})
			}
			props = append(props, ObjProp{Sp: Span{Start: pStart, End: val.Span().End}, Kind: ObjPropInit, Shorthand: true, Key: keyExpr, KeyName: keyName, Value: val})
		}
		if p.cur.kind == tokComma {
			p.next()
			continue
		}
		break
	}
	closeTok := p.expect(tokRBrace)
	return p.arena.objectExpr(ObjectExpr{Sp: Span{Start: open.start, End: closeTok.end}, Props: p.arena.copyObjProps(props), SpreadComma: spreadComma})
}

func (p *parser) parseFuncExpr(isAsync bool) *FuncExpr {
	// Parse function [*] [name] (params) { body }, where new.target is allowed.
	start := p.cur.start
	fnStart := p.asyncStart(isAsync, start)
	p.expect(tokFunction)
	isGen := false
	if p.cur.kind == tokStar {
		isGen = true
		p.next()
	}
	defer p.enterFunction(isGen)()

	// Parse the optional name, type parameters and parameters.
	name := ""
	nameAt := p.cur.start
	if p.cur.kind == tokIdent {
		name = p.next().text
	}
	if p.typescript && p.cur.kind == tokLT {
		p.skipTypeArgsOrParams()
	}
	params := p.parseParamList(false)
	if p.typescript && p.cur.kind == tokColon {
		p.next()
		p.skipTSType()
	}

	// Parse the body inside the function context.
	body := p.parseFuncBody(funcCtx{params: params, name: name, nameAt: nameAt, isAsync: isAsync, isGen: isGen, start: fnStart})

	// Report a body error and build the expression node.
	if p.err != nil {
		return nil
	}
	return &FuncExpr{
		Sp:        Span{Start: start, End: body.Sp.End},
		Name:      name,
		Params:    params,
		Body:      body,
		Async:     isAsync,
		Generator: isGen,
	}
}

func (p *parser) parseClassExpr() *ClassExpr {
	// Parse class [Name] [extends Super] { members... }.
	start := p.cur.start
	p.expect(tokClass)

	// A class, from its name on, is strict code.
	outer := p.strict
	p.strict = true
	defer func() { p.strict = outer }()
	name := ""
	if p.cur.kind == tokIdent {
		tok := p.next()
		name = tok.text
		p.checkBinding(name, tok.start, true)
	}
	if p.typescript && p.cur.kind == tokLT {
		p.skipTypeArgsOrParams()
	}

	// Parse the extends clause and the class body, then build the node.
	var sup Expr
	if p.cur.kind == tokExtends {
		p.next()
		sup = p.parseLeftHandSideExpr()
	}
	members, end, tsErr := p.parseClassBody(false)
	if p.err != nil {
		return nil
	}
	return &ClassExpr{Sp: Span{Start: start, End: end}, Name: name, Super: sup, Members: members, TSErr: tsErr}
}

func (p *parser) parsePropertyKey() (Expr, string) {
	// Parse an identifier, keyword, string, or number property key.
	tok := p.cur
	switch tok.kind {
	case tokString:
		p.next()
		return p.arena.strLit(StrLit{Sp: Span{Start: tok.start, End: tok.end}, Val: tok.text}), tok.text
	case tokNumber:
		p.next()
		return p.arena.numLit(NumLit{Sp: Span{Start: tok.start, End: tok.end}, Val: tok.num, Raw: tok.raw}), NumToString(tok.num)
	case tokBigInt:
		p.next()
		return &BigIntLit{Sp: Span{Start: tok.start, End: tok.end}, Val: tok.bigInt, Raw: tok.raw}, tok.bigInt.String()
	case tokPrivateIdent:
		// Class members take their private names before calling here, so a
		// private name is an object literal's or pattern's key.
		p.fail("Private identifier '"+tok.text+"' is not allowed in property names", tok.start)
		p.next()
		return p.arena.identExpr(IdentExpr{Sp: Span{Start: tok.start, End: tok.end}, Name: tok.text}), tok.text
	default:
		prop := p.expectPropName()
		return p.arena.identExpr(IdentExpr{Sp: Span{Start: prop.start, End: prop.end}, Name: prop.text}), prop.text
	}
}

func (p *parser) expectIdentName() token {
	// Consume a binding/reference identifier token.
	if p.cur.kind == tokIdent {
		return p.next()
	}
	p.failIdentExpected(p.cur.start)
	return p.cur
}

// failIdentExpected records the token at at, where a name belongs, as acorn
// names it: a reserved word as a keyword, anything else as unexpected.
func (p *parser) failIdentExpected(at uint32) {
	word := p.lex.src[at:p.cur.end]
	switch {
	case p.cur.start != at:
		p.fail(unexpectedToken(p.lex.src, at), at)
	case word == "enum":
		p.fail("The keyword 'enum' is reserved", at)
	case slices.Contains(unexpectedKeywords, word):
		p.fail("Unexpected keyword '"+word+"'", at)
	default:
		p.fail(unexpectedToken(p.lex.src, at), at)
	}
}

func (p *parser) expectPropName() token {
	// Consume an identifier or reserved keyword allowed as a property name.
	p.takeUndetermined()
	if p.cur.kind == tokIdent || p.cur.kind >= tokBreak {
		tok := p.advance()
		if tok.text == "" {
			tok.text = p.lex.src[tok.start:tok.end]
		}
		return tok
	}
	p.fail(unexpectedToken(p.lex.src, p.cur.start), p.cur.start)
	return p.cur
}

// isBlankSource reports whether src contains only whitespace/comments.
func isBlankSource(src string) bool {
	return strings.TrimSpace(src) == ""
}

// privateScope is one class body's private names: those its members declare
// and those its code uses, with where each use starts.
type privateScope struct {
	declared map[string]bool
	// accessors records the accessor kinds each private name has so far:
	// privGet, privSet, or privFull for any other member.
	accessors map[string]uint8
	used      []privateUse
}

// Private name declaration kinds, as bits of privateScope.accessors.
const (
	privGet  uint8 = 1
	privSet  uint8 = 2
	privFull       = privGet | privSet
)

// repeatPrivate records private name repeated at at, keeping the first.
func (p *parser) repeatPrivate(name string, at uint32) {
	if p.privateDup == nil {
		p.privateDup = parseErrorAt("Identifier '"+name+"' has already been declared", at)
	}
}

// declarePrivate declares private name in the innermost class body for a
// member of kind, reporting false for a repeat other than the second half of
// a getter and setter pair.
func (p *parser) declarePrivate(name string, kind ClassMemberKind) bool {
	// Name which part of the name this member claims.
	top := &p.privates[len(p.privates)-1]
	bit := privFull
	switch kind {
	case ClassGetter:
		bit = privGet
	case ClassSetter:
		bit = privSet
	}
	had := top.accessors[name]
	if had&bit != 0 || (had != 0 && bit == privFull) {
		return false
	}
	if top.accessors == nil {
		top.accessors = make(map[string]uint8)
	}
	top.accessors[name] = had | bit
	return true
}

// privateUse is a private name used at byte offset at.
type privateUse struct {
	name string
	at   uint32
}

// privateName consumes the private identifier at the cursor, records its use
// in the innermost class body, and returns its node. Outside any class body
// it fails as psychoscript's parser does.
func (p *parser) privateName() *PrivateNameExpr {
	tok := p.cur
	p.next()
	if len(p.privates) == 0 {
		p.fail("SyntaxError: "+privateUnsupported, tok.start)
	} else {
		top := &p.privates[len(p.privates)-1]
		top.used = append(top.used, privateUse{name: tok.text, at: tok.start})
	}
	return &PrivateNameExpr{Sp: Span{Start: tok.start, End: tok.end}, Name: tok.text, Use: tok.start}
}

// privateMember parses the private key after '.' or '?.' on obj as a computed
// member whose key is the private name.
func (p *parser) privateMember(obj Expr, optional bool) Expr {
	// No private name is read through super; the reference's parser
	// refuses it at the keyword.
	if _, isSuper := obj.(*SuperExpr); isSuper {
		p.fail("Private fields cannot be accessed on super", obj.Span().Start)
		return nil
	}
	name := p.privateName()
	name.Use = obj.Span().Start
	return &MemberExpr{Sp: Span{Start: obj.Span().Start, End: name.Sp.End},
		Object: obj, Property: name, Computed: true, Optional: optional}
}

// closePrivateScope ends a class body: a used name the body doesn't declare
// must be declared by an enclosing class body, and with none it is the parse
// error psychoscript reports for an undeclared private name.
func (p *parser) closePrivateScope() {
	top := p.privates[len(p.privates)-1]
	p.privates = p.privates[:len(p.privates)-1]
	for _, u := range top.used {
		if top.accessors[u.name] != 0 {
			continue
		}
		if len(p.privates) == 0 {
			p.fail("SyntaxError: "+privateUnsupported, u.at)
			return
		}
		outer := &p.privates[len(p.privates)-1]
		outer.used = append(outer.used, u)
	}
}

// isLiteralPattern reports whether e is an array or object literal, which
// only a plain = may destructure into.
func isLiteralPattern(e Expr) bool {
	switch t := e.(type) {
	case *ArrayExpr, *ObjectExpr:
		return true
	case *ParenExpr:
		return isLiteralPattern(t.Expr)
	}
	return false
}

// checkForHead fails on a for-in or for-of head psychoscript rejects: more
// than one declaration, an initializer other than a sloppy for-in var's
// plain name, or a for-of left side that is the bare name async.
func (p *parser) checkForHead(decl *VarDecl, left Expr, isOf, isAwait bool) {
	// A using declaration may head only a for-of.
	if decl != nil && decl.Using && !isOf {
		p.fail("The left-hand side of a for...in statement cannot be an using declaration", decl.Sp.Start)
		return
	}

	// acorn reads a second declaration as the end of the head and fails
	// at the in or of after it.
	if decl != nil && len(decl.Decls) > 1 {
		at := nextTokenStart(p.lex.src, decl.Sp.End)
		p.fail(unexpectedToken(p.lex.src, at), at)
		return
	}
	if decl != nil && decl.Decls[0].Init != nil {
		_, plain := decl.Decls[0].ID.(*IdentPattern)
		if isOf || p.strict || decl.Kind != VarKindVar || !plain {
			loop := "for-in"
			if isOf {
				loop = "for-of"
			}
			p.fail(loop+" loop variable declaration may not have an initializer", decl.Sp.Start)
		}
		return
	}

	// A left side that failed to parse has nothing to check.
	if left == nil {
		return
	}

	// acorn reads async of as an arrow head and fails at the token after
	// of; oxc parses past it, as past a for-of left side that begins with
	// the name let.
	if id, ok := left.(*IdentExpr); ok && isOf && !isAwait && id.Name == "async" {
		of := nextTokenStart(p.lex.src, id.Sp.End)
		at := nextTokenStart(p.lex.src, of+2)
		p.recoverAt(parseErrorAt(unexpectedToken(p.lex.src, at), at))
	}
	if isOf && strings.HasPrefix(p.lex.src[left.Span().Start:], "let") {
		p.recoverAt(parseErrorAt("The left-hand side of a for-of loop may not start with 'let'", left.Span().Start))
	}
	p.coverTarget(left, false)
}
