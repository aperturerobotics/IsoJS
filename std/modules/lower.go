package modules

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Names of the parameters every lowered module factory receives, and the runtime calls it makes.
const (
	runtimeParam       = "__ps_mod"
	exportsParam       = "__ps_exports"
	requireCall        = runtimeParam + ".require"
	dynamicImportCall  = runtimeParam + ".import"
	reexportAllCall    = runtimeParam + ".reexportAll"
	useStrictDirective = "\"use strict\";"
)

// Import kind labels passed to the runtime's require call.
const (
	importKindLabelJS   = "js"
	importKindLabelJSON = "json"
)

// The only import attribute a module may carry, and the only value it may have.
const (
	jsonAttributeKey   = "type"
	jsonAttributeValue = "json"
)

// maxNesting is the deepest a module may nest delimiters and template substitutions, the same 2,000-level ceiling
// psychoscript puts on the AST of a module before lowering it.
const maxNesting = 2000

// nestingTooDeep is the syntax error a module nested past maxNesting reports.
var nestingTooDeep = fmt.Sprintf("Program is nested more than %d levels deep.", maxNesting)

// syntaxErrorDirective marks a comment that forces a parse failure with the text that follows it.
const syntaxErrorDirective = "@syntax-error:"

// hashbangPrefix starts an interpreter line that is not part of the program.
const hashbangPrefix = "#!"

// defaultExportName is the export name an export default declaration binds.
const defaultExportName = "default"

// StaticImport describes a single static import declaration found in module source.
type StaticImport struct {
	// Specifier is the specifier that is imported.
	Specifier string
	// Kind is how the specifier is imported.
	Kind ImportKind
}

// analyzeModule finds a module's runtime imports and whether it awaits at its top level, validating its
// syntax and import attributes on the way.
func analyzeModule(code string, name string, typescript bool) (ModuleAnalysis, *ModuleError) {
	// Parse the module, then report a syntax error as it is.
	parsed, err := parseModule(code, name, typescript)
	if err != nil {
		return ModuleAnalysis{}, err
	}

	// Collect each distinct runtime import once, in source order.
	type importKey struct {
		specifier string
		kind      ImportKind
	}
	seen := make(map[importKey]bool)
	var imports []StaticImport
	for _, decl := range parsed.decls {
		if !decl.loadsModule() {
			continue
		}
		key := importKey{specifier: decl.specifier, kind: decl.importKind}
		if seen[key] {
			continue
		}
		seen[key] = true
		imports = append(imports, StaticImport{Specifier: decl.specifier, Kind: decl.importKind})
	}
	return ModuleAnalysis{LocalHasTLA: parsed.scope.hasTLA, StaticImports: imports}, nil
}

// lowerModule rewrites an ES module or entry program into code the module runtime evaluates: imports become
// __ps_mod.require calls, exports become live getters, and dynamic import() becomes __ps_mod.import. Lines and
// columns of the original source are preserved after a single prologue line.
func lowerModule(
	code string,
	name string,
	typescript bool,
	kind LowerKind,
	depHasTLA func(specifier string) bool,
) (LoweredModule, *ModuleError) {
	// Parse the module and report any syntax error.
	parsed, err := parseModule(code, name, typescript)
	if err != nil {
		return LoweredModule{}, err
	}

	// An entry without module syntax runs exactly as written.
	if kind.IsEntry && len(parsed.decls) == 0 && len(parsed.scope.dynamicImports) == 0 {
		return LoweredModule{Code: code}, nil
	}

	// Collect the imports, exports and dynamic imports, and produce the lowered
	// code.
	lowering := newLowerer(parsed, kind, depHasTLA)
	lowering.collect()
	return lowering.finish(), nil
}

// lineColumn returns the 1-based line and 1-based UTF-16 column of a byte offset in code.
func lineColumn(code string, offset int) (uint32, uint32) {
	// Count lines and UTF-16 units up to the offset, snapped to a character
	// boundary.
	at := runeBoundary(code, offset)
	before := code[:at]
	line := uint32(strings.Count(before, "\n") + 1)
	lineStart := strings.LastIndexByte(before, '\n') + 1
	column := uint32(utf16Width(code[lineStart:at]) + 1)
	return line, column
}

// runeBoundary clamps offset into code and moves it back to the start of a UTF-8 sequence.
func runeBoundary(code string, offset int) int {
	offset = max(0, min(offset, len(code)))
	for offset > 0 && offset < len(code) && !utf8.RuneStart(code[offset]) {
		offset--
	}
	return offset
}

// utf16Width counts the UTF-16 code units of text.
func utf16Width(text string) int {
	width := 0
	for _, r := range text {
		width += utf16.RuneLen(r)
	}
	return width
}

// syntaxFailure builds the parse error a module reports, located at a byte offset of its source.
func syntaxFailure(name, code, reason string, offset int) *ModuleError {
	line, column := lineColumn(code, offset)
	return &ModuleError{
		Kind:    ModuleErrorParse,
		Name:    name,
		Message: reason,
		Diag: &Diagnostic{
			Kind:     DiagnosticParse,
			Message:  fmt.Sprintf("SyntaxError: %s\n    at %s:%d:%d", reason, name, line, column),
			Location: &Location{Line: line, Column: column},
		},
	}
}

// ---------------------------------------------------------------------------
// Parsing
// ---------------------------------------------------------------------------

// declKind classifies a top-level module declaration.
type declKind uint8

const (
	// declImport is import ... from "m" or import "m".
	declImport declKind = iota
	// declExportFrom is export { a as b } from "m".
	declExportFrom
	// declExportAll is export * from "m" or export * as ns from "m".
	declExportAll
	// declExportLocal is export { a as b } without a source.
	declExportLocal
	// declExportBinding is export const|let|var|function|class, which keeps its declaration.
	declExportBinding
	// declExportDefaultNamed is export default function f / class C, which keeps its declaration.
	declExportDefaultNamed
	// declExportDefaultExpr is export default <expression> or an anonymous function or class.
	declExportDefaultExpr
	// declExportKeyword is a TypeScript declaration whose export keyword alone is dropped.
	declExportKeyword
)

// importBinding is one local name an import declaration binds.
type importBinding struct {
	local     string
	imported  string
	namespace bool
	typeOnly  bool
	offset    int
}

// exportEntry is one name an export list or export declaration makes visible.
type exportEntry struct {
	exported string
	local    string
	typeOnly bool
	offset   int
}

// moduleDecl is one top-level import or export declaration and how to lower it.
type moduleDecl struct {
	kind declKind
	// start and end delimit the source span the declaration's module syntax occupies and lowering removes.
	start, end int
	specifier  string
	importKind ImportKind
	typeOnly   bool
	bindings   []importBinding
	exports    []exportEntry
	// namespaceAs names the export of export * as name.
	namespaceAs string
	// semicolonAt is where an anonymous default function or class ends, or -1.
	semicolonAt int
}

// loadsModule reports whether the declaration makes the runtime load its specifier.
func (d *moduleDecl) loadsModule() bool {
	switch d.kind {
	case declImport, declExportFrom, declExportAll:
		return !d.typeOnly
	default:
		return false
	}
}

// scopeFacts records what a walk of the token stream learned about the module's top level.
type scopeFacts struct {
	hasTLA         bool
	hasReturn      bool
	dynamicImports [][2]token
}

// parsedModule is a module's token stream and everything discovered from it.
type parsedModule struct {
	code       string
	lexCode    string
	name       string
	typescript bool
	tokens     []token
	// templates holds the lexed substitutions of each template literal, keyed by the literal's start offset.
	templates map[int][][]token
	// templateEnds memoizes the end of each closed template literal in lexCode, keyed by its start offset.
	templateEnds map[int]int
	// nesting is how deeply the tokens checkTokens is checking sit: the delimiters and template substitutions
	// around them.
	nesting     int
	hashbangEnd int
	decls       []moduleDecl
	scope       scopeFacts
}

// parseModule lexes and validates code, then collects its top-level declarations and scope facts.
func parseModule(code, name string, typescript bool) (*parsedModule, *ModuleError) {
	// Start with empty template tables; lexing and checking fill them.
	parsed := &parsedModule{
		code:         code,
		lexCode:      code,
		name:         name,
		typescript:   typescript,
		templates:    make(map[int][][]token),
		templateEnds: make(map[int]int),
	}

	// Hide a hashbang line from the lexer without moving any offset.
	if strings.HasPrefix(code, hashbangPrefix) {
		end := strings.IndexByte(code, '\n')
		if end < 0 {
			end = len(code)
		}
		parsed.hashbangEnd = end
		parsed.lexCode = strings.Repeat(" ", end) + code[end:]
	}

	// Lex once, memoizing template ends, then validate literals, delimiters and nesting, then walk scopes.
	parsed.tokens = lexTokens(parsed.lexCode, 0, parsed.templateEnds)
	if err := parsed.checkComments(); err != nil {
		return nil, err
	}
	if err := parsed.checkTokens(parsed.tokens); err != nil {
		return nil, err
	}
	walker := scopeWalker{module: parsed}
	walker.walk(parsed.tokens, false)
	if err := parsed.collectDeclarations(); err != nil {
		return nil, err
	}
	return parsed, nil
}

// fail reports a syntax error at a byte offset.
func (p *parsedModule) fail(reason string, offset int) *ModuleError {
	return syntaxFailure(p.name, p.code, reason, offset)
}

// unexpected reports the token at index i as unexpected.
func (p *parsedModule) unexpected(i int) *ModuleError {
	tok := p.at(i)
	if tok.kind == tokEOF {
		return p.fail("Unexpected end of input", tok.start)
	}
	return p.fail(fmt.Sprintf("Unexpected token '%s'", tok.text), tok.start)
}

// at returns the top-level token at index i, or an end-of-input token past the end.
func (p *parsedModule) at(i int) token {
	return tokenAt(p.tokens, i, len(p.code))
}

// tokenAt returns tokens[i], or an end-of-input token at offset eof when i is out of range.
func tokenAt(tokens []token, i, eof int) token {
	if i >= 0 && i < len(tokens) {
		return tokens[i]
	}
	return token{kind: tokEOF, start: eof, end: eof}
}

// isIdent reports whether the token at i is the identifier text.
func (p *parsedModule) isIdent(i int, text string) bool {
	return isIdentToken(p.at(i), text)
}

// isPunct reports whether the token at i is the punctuator text.
func (p *parsedModule) isPunct(i int, text string) bool {
	return isPunctToken(p.at(i), text)
}

// isIdentToken reports whether tok is the identifier text.
func isIdentToken(tok token, text string) bool {
	return tok.kind == tokIdent && tok.text == text
}

// isPunctToken reports whether tok is the punctuator text.
func isPunctToken(tok token, text string) bool {
	return tok.kind == tokPunct && tok.text == text
}

// isNameToken reports whether tok can name an import or export: an identifier or a string literal.
func isNameToken(tok token) bool {
	return tok.kind == tokIdent || tok.kind == tokString
}

// moduleExportName returns the name an identifier or string-literal token spells.
func moduleExportName(tok token) string {
	if tok.kind == tokString {
		return unquoteJS(tok.text)
	}
	return tok.text
}

// checkComments scans the whitespace between tokens for unterminated block comments and syntax-error
// directives.
func (p *parsedModule) checkComments() *ModuleError {
	gapStart := p.hashbangEnd
	for i := 0; i <= len(p.tokens); i++ {
		gapEnd := len(p.lexCode)
		if i < len(p.tokens) {
			gapEnd = p.tokens[i].start
		}
		if err := p.checkGap(gapStart, gapEnd); err != nil {
			return err
		}
		if i < len(p.tokens) {
			gapStart = p.tokens[i].end
		}
	}
	return nil
}

// checkGap inspects the comments in one whitespace gap.
func (p *parsedModule) checkGap(start, end int) *ModuleError {
	code := p.lexCode
	for i := start; i+1 < end; i++ {
		if code[i] != '/' {
			continue
		}
		var body string
		switch code[i+1] {
		case '/':
			lineEnd := strings.IndexByte(code[i:end], '\n')
			if lineEnd < 0 {
				lineEnd = end - i
			}
			body = code[i+2 : i+lineEnd]
			if err := p.checkDirective(body, i); err != nil {
				return err
			}
			i += lineEnd
		case '*':
			closing := strings.Index(code[i+2:], "*/")
			if closing < 0 {
				return p.fail("Unterminated comment", i)
			}
			body = code[i+2 : i+2+closing]
			if err := p.checkDirective(body, i); err != nil {
				return err
			}
			i += closing + 3
		}
	}
	return nil
}

// checkDirective fails when a comment body starts with the syntax-error directive.
func (p *parsedModule) checkDirective(body string, offset int) *ModuleError {
	// Ignore a comment that is not the directive, and otherwise fail with the
	// first line of the reason after it.
	trimmed := strings.TrimSpace(body)
	if !strings.HasPrefix(trimmed, syntaxErrorDirective) {
		return nil
	}
	reason := strings.TrimSpace(strings.TrimPrefix(trimmed, syntaxErrorDirective))
	if newline := strings.IndexByte(reason, '\n'); newline >= 0 {
		reason = strings.TrimSpace(reason[:newline])
	}
	return p.fail(reason, offset)
}

// checkTokens validates literal termination and delimiter balance, lexing template substitutions as it goes. It
// refuses code nested more than maxNesting delimiters and template substitutions deep, so lowering and the compiler
// after it never recurse without bound.
func (p *parsedModule) checkTokens(tokens []token) *ModuleError {
	// Check each token at the nesting of the enclosing substitution plus the delimiters open around it.
	var open []token
	base := p.nesting
	defer func() { p.nesting = base }()
	for _, tok := range tokens {
		switch tok.kind {
		case tokString:
			if !stringClosed(tok.text) {
				return p.fail("Unterminated string constant", tok.start)
			}
		case tokRegex:
			if !regexClosed(tok.text) {
				return p.fail("Unterminated regular expression", tok.start)
			}
		case tokTemplate:
			p.nesting = base + len(open) + 1
			if p.nesting > maxNesting {
				return p.fail(nestingTooDeep, tok.start)
			}
			if err := p.checkTemplate(tok); err != nil {
				return err
			}
		case tokPunct:
			if err := checkDelimiter(p, tok, &open); err != nil {
				return err
			}
			if base+len(open) > maxNesting {
				return p.fail(nestingTooDeep, tok.start)
			}
		}
	}
	if len(open) > 0 {
		unclosed := open[len(open)-1]
		return p.fail(fmt.Sprintf("Unexpected end of input: '%s' is never closed", unclosed.text), unclosed.start)
	}
	return nil
}

// checkTemplate validates a template literal and records the tokens of each of its substitutions. Templates nested in
// a substitution are skipped through templateEnds while it is scanned and lexed, so each byte is scanned a bounded
// number of times however deeply templates nest.
func (p *parsedModule) checkTemplate(tok token) *ModuleError {
	// Find the substitutions, then lex and check each in place over lexCode.
	_, substitutions, closed := scanTemplateParts(p.lexCode, tok.start, p.templateEnds)
	if !closed {
		return p.fail("Unterminated template literal", tok.start)
	}
	lexed := make([][]token, 0, len(substitutions))
	for _, span := range substitutions {
		subTokens := lexTokens(p.lexCode[:span[1]], span[0], p.templateEnds)
		if err := p.checkTokens(subTokens); err != nil {
			return err
		}
		lexed = append(lexed, subTokens)
	}
	p.templates[tok.start] = lexed
	return nil
}

// closingFor maps each closing delimiter to the opening one it matches.
var closingFor = map[string]string{")": "(", "]": "[", "}": "{"}

// checkDelimiter pushes opening delimiters and checks each closing one against the innermost open delimiter.
func checkDelimiter(p *parsedModule, tok token, open *[]token) *ModuleError {
	switch tok.text {
	case "(", "[", "{":
		*open = append(*open, tok)
	case ")", "]", "}":
		stack := *open
		if len(stack) == 0 || stack[len(stack)-1].text != closingFor[tok.text] {
			return p.fail(fmt.Sprintf("Unexpected token '%s'", tok.text), tok.start)
		}
		*open = stack[:len(stack)-1]
	}
	return nil
}

// stringClosed reports whether a string token ends with an unescaped copy of its opening quote.
func stringClosed(text string) bool {
	if len(text) < 2 || text[len(text)-1] != text[0] {
		return false
	}
	backslashes := 0
	for i := len(text) - 2; i > 0 && text[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 0
}

// regexClosed reports whether a regular expression token reaches its closing slash.
func regexClosed(text string) bool {
	inClass := false
	for i := 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '/':
			if !inClass {
				return true
			}
		case '\n':
			return false
		}
	}
	return false
}

// templateParts scans the template literal at start the way the lexer does, returning its end, the byte
// ranges of its substitutions and whether a closing backtick was found.
func templateParts(code string, start int) (int, [][2]int, bool) {
	return scanTemplateParts(code, start, nil)
}

// scanTemplateParts is templateParts skipping nested template literals through the ends memo of scanTemplate.
func scanTemplateParts(code string, start int, ends map[int]int) (int, [][2]int, bool) {
	// Walk the literal's text, recording each substitution's span up to its matching brace.
	var substitutions [][2]int
	n := len(code)
	i := start + 1
	for i < n {
		switch {
		case code[i] == '\\':
			i += 2
		case code[i] == backtickByte:
			return i + 1, substitutions, true
		case code[i] == '$' && i+1 < n && code[i+1] == '{':
			i += 2
			exprStart := i
			depth := 1
			for i < n && depth > 0 {
				switch code[i] {
				case '\\':
					i += 2
					continue
				case '\'', '"':
					i = scanQuotedString(code, i, code[i])
					continue
				case backtickByte:
					i = scanTemplate(code, i, ends)
					continue
				case '{':
					depth++
				case '}':
					depth--
				}
				i++
			}
			exprEnd := min(i, n)
			if depth == 0 {
				exprEnd = i - 1
			}
			substitutions = append(substitutions, [2]int{exprStart, exprEnd})
		default:
			i++
		}
	}
	return n, substitutions, false
}

// ---------------------------------------------------------------------------
// Scope walking: top-level await, top-level return and dynamic import
// ---------------------------------------------------------------------------

// frameKind classifies an open delimiter during the scope walk.
type frameKind uint8

const (
	frameParen frameKind = iota
	frameBracket
	frameBlock
	frameFunction
	frameClass
)

// scopeFrame is one open delimiter during the scope walk.
type scopeFrame struct {
	kind frameKind
	// owner is the token before an opening parenthesis, which tells a call or parameter list from a condition.
	owner token
	// params marks the parameter list of a function keyword.
	params bool
}

// arrowFrame is an arrow function with an expression body, which has no delimiter of its own.
type arrowFrame struct {
	base      int
	ternaries int
}

// pendingFunction remembers a function keyword until its body opens.
type pendingFunction struct {
	active    bool
	depth     int
	sawParams bool
}

// controlKeywords precede a parenthesized head whose following brace opens a block, not a function body.
var controlKeywords = map[string]bool{
	"if": true, "for": true, "while": true, "switch": true, "catch": true, "with": true, "await": true,
}

// operatorKeywords cannot end an expression: they are binary operators or prefix operators awaiting an operand.
var operatorKeywords = map[string]bool{
	"in": true, "of": true, "instanceof": true, "as": true, "satisfies": true, "typeof": true,
	"void": true, "delete": true, "new": true, "await": true, "yield": true,
}

// binaryKeywords continue the previous line's expression; prefix operator keywords start a new statement.
var binaryKeywords = map[string]bool{
	"in": true, "of": true, "instanceof": true, "as": true, "satisfies": true,
}

// scopeWalker tracks function, arrow, class and static-block scopes across a token stream.
type scopeWalker struct {
	module *parsedModule
}

// walk records top-level await, top-level return and dynamic import calls in tokens. enclosed reports
// whether the tokens already sit inside a function, as a template substitution can.
func (w *scopeWalker) walk(tokens []token, enclosed bool) {
	// Read the scope facts to fill in and the offset that marks the end of the
	// source.
	facts := &w.module.scope
	eof := len(w.module.code)

	// Track the open scopes, the arrow bodies in progress and how many function
	// frames are open.
	var stack []scopeFrame
	var arrows []arrowFrame
	functionFrames := 0

	// Remember a function or class keyword whose body has not opened yet, and the
	// scope that closed last.
	pending := pendingFunction{}
	pendingClass := -1
	lastClosed, lastClosedAt := scopeFrame{}, -1

	// Report whether the walk is currently inside a function.
	inFunction := func() bool { return enclosed || functionFrames > 0 || len(arrows) > 0 }

	// Visit every token, closing the arrow bodies it ends and recording scopes,
	// await, return, function, class and import.
	for i, tok := range tokens {
		prev := tokenAt(tokens, i-1, eof)
		next := tokenAt(tokens, i+1, eof)

		// Close every arrow expression body this token ends.
		for len(arrows) > 0 && arrows[len(arrows)-1].base == len(stack) &&
			w.endsArrowBody(&arrows[len(arrows)-1], prev, tok, i) {
			arrows = arrows[:len(arrows)-1]
		}

		switch tok.kind {
		case tokIdent:
			if isPunctToken(prev, ".") {
				break
			}
			switch tok.text {
			case "await":
				// Covers await expressions and for await (... of ...) alike.
				if !isPunctToken(next, ":") && !inFunction() {
					facts.hasTLA = true
				}
			case "return":
				if !isPunctToken(next, ":") && !inFunction() {
					facts.hasReturn = true
				}
			case "function":
				pending = pendingFunction{active: true, depth: len(stack)}
			case "class":
				pendingClass = len(stack)
			case "import":
				if isPunctToken(next, "(") {
					facts.dynamicImports = append(facts.dynamicImports, [2]token{tok, next})
				}
			}
		case tokTemplate:
			for _, substitution := range w.module.templates[tok.start] {
				w.walk(substitution, inFunction())
			}
		case tokPunct:
			switch tok.text {
			case "(":
				frame := scopeFrame{kind: frameParen, owner: prev}
				if pending.active && pending.depth == len(stack) && !pending.sawParams {
					frame.params = true
				}
				stack = append(stack, frame)
			case "[":
				stack = append(stack, scopeFrame{kind: frameBracket})
			case "{":
				kind := frameBlock
				switch {
				case isPunctToken(prev, "=>"):
					kind = frameFunction
				case pendingClass == len(stack):
					kind = frameClass
					pendingClass = -1
				case pending.active && pending.depth == len(stack) && pending.sawParams:
					kind = frameFunction
					pending = pendingFunction{}
				case isPunctToken(prev, ")") && lastClosedAt == i-1 && callableOwner(lastClosed.owner):
					kind = frameFunction
				case isIdentToken(prev, "static") && len(stack) > 0 && stack[len(stack)-1].kind == frameClass:
					kind = frameFunction
				}
				if kind == frameFunction || kind == frameClass {
					functionFrames++
				}
				stack = append(stack, scopeFrame{kind: kind})
			case ")", "]", "}":
				if len(stack) == 0 {
					break
				}
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if top.kind == frameFunction || top.kind == frameClass {
					functionFrames--
				}
				if tok.text == ")" {
					lastClosed, lastClosedAt = top, i
					if top.params {
						pending.sawParams = true
					}
				}
			case "=>":
				if next.kind != tokEOF && !isPunctToken(next, "{") {
					arrows = append(arrows, arrowFrame{base: len(stack)})
				}
			case "?":
				optionalChain := isPunctToken(next, ".") && next.start == tok.end
				if !optionalChain && len(arrows) > 0 && arrows[len(arrows)-1].base == len(stack) {
					arrows[len(arrows)-1].ternaries++
				}
			case ":":
				if len(arrows) > 0 && arrows[len(arrows)-1].base == len(stack) && arrows[len(arrows)-1].ternaries > 0 {
					arrows[len(arrows)-1].ternaries--
				}
			}
		}
	}
}

// endsArrowBody reports whether tok, at the arrow's own nesting depth, ends its expression body.
func (w *scopeWalker) endsArrowBody(arrow *arrowFrame, prev, tok token, index int) bool {
	if tok.kind == tokPunct {
		switch tok.text {
		case ",", ";", ")", "]", "}":
			return true
		case ":":
			return arrow.ternaries == 0
		}
	}
	return index > 0 && w.module.asiBreak(prev, tok)
}

// callableOwner reports whether a parenthesized group introduced by owner is a parameter list, so a brace
// right after it opens a function body.
func callableOwner(owner token) bool {
	switch owner.kind {
	case tokIdent:
		return !controlKeywords[owner.text]
	case tokPunct:
		return owner.text == "]" || owner.text == ">" || owner.text == "*"
	default:
		return false
	}
}

// asiBreak reports whether a line break between prev and next ends a statement: prev completes an expression
// and next can only start a new one.
func (p *parsedModule) asiBreak(prev, next token) bool {
	if next.start <= prev.end || strings.IndexByte(p.lexCode[prev.end:next.start], '\n') < 0 {
		return false
	}
	return endsExpression(prev) && startsStatement(next)
}

// endsExpression reports whether tok can be the last token of an expression.
func endsExpression(tok token) bool {
	switch tok.kind {
	case tokIdent:
		return !operatorKeywords[tok.text]
	case tokNumber, tokString, tokTemplate, tokRegex:
		return true
	case tokPunct:
		switch tok.text {
		case ")", "]", "}", "++", "--":
			return true
		}
	}
	return false
}

// startsStatement reports whether tok cannot continue the previous line's expression.
func startsStatement(tok token) bool {
	switch tok.kind {
	case tokIdent:
		return !binaryKeywords[tok.text]
	case tokNumber, tokString:
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// Declarations
// ---------------------------------------------------------------------------

// collectDeclarations finds every top-level import and export declaration, outside nested blocks.
func (p *parsedModule) collectDeclarations() *ModuleError {
	depth := 0
	for i := 0; i < len(p.tokens); i++ {
		tok := p.tokens[i]
		if tok.kind == tokPunct {
			switch tok.text {
			case "(", "[", "{":
				depth++
			case ")", "]", "}":
				depth = max(0, depth-1)
			}
			continue
		}
		if depth != 0 || tok.kind != tokIdent || p.isPunct(i-1, ".") {
			continue
		}

		// Dispatch on the declaration keyword; each parser returns where scanning resumes.
		var decl *moduleDecl
		var resume int
		var err *ModuleError
		switch tok.text {
		case "import":
			if p.isPunct(i+1, "(") || p.isPunct(i+1, ".") {
				continue
			}
			decl, resume, err = p.parseImport(i)
		case "export":
			decl, resume, err = p.parseExport(i)
		default:
			continue
		}
		if err != nil {
			return err
		}
		if decl != nil {
			p.decls = append(p.decls, *decl)
		}
		i = max(i, resume-1)
	}
	return nil
}

// parseImport parses the import declaration at index i. TypeScript import-equals declarations are left alone.
func (p *parsedModule) parseImport(i int) (*moduleDecl, int, *ModuleError) {
	// Start the declaration at the import keyword.
	decl := &moduleDecl{kind: declImport, start: p.tokens[i].start, semicolonAt: -1}
	j := i + 1

	// Read a side-effect import's source, or else the optional default, namespace
	// and named bindings followed by from and the source.
	if p.at(j).kind == tokString {
		// A side-effect import names only its source.
		decl.specifier = unquoteJS(p.at(j).text)
		j++
	} else {
		// import type X / import type { ... } / import type * as ns is erased in TypeScript.
		if p.typescript && p.isIdent(j, "type") {
			after := p.at(j + 1)
			if isPunctToken(after, "{") || isPunctToken(after, "*") || (after.kind == tokIdent && p.isIdent(j+2, "from")) {
				decl.typeOnly = true
				j++
			}
		}

		// Source and deferred phase imports are not supported.
		if tok := p.at(j); !decl.typeOnly && tok.kind == tokIdent && (tok.text == "source" || tok.text == "defer") {
			after := p.at(j + 1)
			if isPunctToken(after, "*") || (after.kind == tokIdent && !(after.text == "from" && p.at(j+2).kind == tokString)) {
				return nil, j, p.fail("This form of `import` is not supported.", decl.start)
			}
		}

		// A default binding, unless the identifier is the from keyword itself. Further bindings need a comma.
		moreBindings := true
		if tok := p.at(j); tok.kind == tokIdent && !(tok.text == "from" && p.at(j+1).kind == tokString) {
			if p.isPunct(j+1, "=") {
				return nil, j, nil
			}
			decl.bindings = append(decl.bindings, importBinding{local: tok.text, imported: defaultExportName, offset: tok.start})
			j++
			moreBindings = p.isPunct(j, ",")
			if moreBindings {
				j++
				if !p.isPunct(j, "*") && !p.isPunct(j, "{") {
					return nil, j, p.unexpected(j)
				}
			}
		}

		// A namespace binding or a list of named bindings.
		switch {
		case !moreBindings:
		case p.isPunct(j, "*"):
			local := p.at(j + 2)
			if !p.isIdent(j+1, "as") || local.kind != tokIdent {
				return nil, j, p.unexpected(j + 1)
			}
			decl.bindings = append(decl.bindings, importBinding{local: local.text, namespace: true, offset: p.at(j).start})
			j += 3
		case p.isPunct(j, "{"):
			entries, next, err := p.parseSpecifierList(j)
			if err != nil {
				return nil, j, err
			}
			allTypes := len(entries) > 0 && len(decl.bindings) == 0
			for _, entry := range entries {
				decl.bindings = append(decl.bindings, importBinding{
					local: entry.exported, imported: entry.local, typeOnly: entry.typeOnly, offset: entry.offset,
				})
				allTypes = allTypes && entry.typeOnly
			}
			if p.typescript && allTypes {
				decl.typeOnly = true
			}
			j = next
		}

		if !p.isIdent(j, "from") || p.at(j+1).kind != tokString {
			return nil, j, p.unexpected(j)
		}
		decl.specifier = unquoteJS(p.at(j + 1).text)
		j += 2
	}

	// Import attributes, then an optional semicolon.
	kind, next, err := p.parseAttributes(j, decl.specifier)
	if err != nil {
		return nil, j, err
	}
	decl.importKind = kind
	j = p.skipSemicolon(next)
	decl.end = p.at(j - 1).end

	// Refuse a JSON import of anything but the default export, unless the name is
	// a namespace or a type erased in TypeScript.
	if kind == ImportKindJSON {
		for _, binding := range decl.bindings {
			if binding.namespace || binding.imported == defaultExportName || (p.typescript && binding.typeOnly) {
				continue
			}
			return nil, j, p.fail(jsonExportMissing(decl.specifier, binding.imported), binding.offset)
		}
	}
	return decl, j, nil
}

// jsonExportMissing is the error for a JSON module import or re-export of anything but its default export.
func jsonExportMissing(specifier, name string) string {
	return fmt.Sprintf("JSON module '%s' does not provide an export named '%s'.", specifier, name)
}

// skipSemicolon steps over a semicolon at index j, if there is one.
func (p *parsedModule) skipSemicolon(j int) int {
	if p.isPunct(j, ";") {
		return j + 1
	}
	return j
}

// parseSpecifierList parses { a, b as c, type T, "s" as d } at index j. Each entry's local is the name
// before as, and exported the name after it.
func (p *parsedModule) parseSpecifierList(j int) ([]exportEntry, int, *ModuleError) {
	var entries []exportEntry
	k := j + 1
	for !p.isPunct(k, "}") {
		entry := exportEntry{offset: p.at(k).start}
		if p.typescript && p.isIdent(k, "type") && isTypeModifierFollower(p.at(k+1)) {
			entry.typeOnly = true
			k++
		}
		name := p.at(k)
		if !isNameToken(name) {
			return nil, k, p.unexpected(k)
		}
		entry.local = moduleExportName(name)
		entry.exported = entry.local
		k++
		if p.isIdent(k, "as") {
			alias := p.at(k + 1)
			if !isNameToken(alias) {
				return nil, k, p.unexpected(k + 1)
			}
			entry.exported = moduleExportName(alias)
			k += 2
		}
		entries = append(entries, entry)
		if p.isPunct(k, ",") {
			k++
		} else if !p.isPunct(k, "}") {
			return nil, k, p.unexpected(k)
		}
	}
	return entries, k + 1, nil
}

// isTypeModifierFollower reports whether the token after type makes it a type-only modifier rather than a
// binding named type.
func isTypeModifierFollower(tok token) bool {
	return isNameToken(tok) && !isIdentToken(tok, "as")
}

// parseAttributes parses an optional with { ... } clause at index j and returns the import kind it requests.
// The legacy assert { ... } form is rejected.
func (p *parsedModule) parseAttributes(j int, specifier string) (ImportKind, int, *ModuleError) {
	// Reject the legacy assert form, and return a JavaScript import when there is
	// no with clause.
	if p.isIdent(j, "assert") && p.isPunct(j+1, "{") {
		return ImportKindJS, j, p.fail("Import assertions (`assert`) are not supported; use `with` for import attributes.", p.at(j).start)
	}
	if !p.isIdent(j, "with") || !p.isPunct(j+1, "{") {
		return ImportKindJS, j, nil
	}

	// Each entry is key: "value"; only type: "json" is accepted, once.
	kind := ImportKindJS
	seen := make(map[string]bool)
	k := j + 2
	for !p.isPunct(k, "}") {
		keyTok := p.at(k)
		if !isNameToken(keyTok) || !p.isPunct(k+1, ":") {
			return kind, k, p.unexpected(k)
		}
		key := moduleExportName(keyTok)
		valueTok := p.at(k + 2)
		if valueTok.kind != tokString {
			return kind, k, p.fail("Import attribute values must be string literals.", valueTok.start)
		}
		value := unquoteJS(valueTok.text)
		switch {
		case seen[key]:
			return kind, k, p.fail(fmt.Sprintf("Duplicate import attribute '%s' on '%s'.", key, specifier), keyTok.start)
		case key != jsonAttributeKey:
			return kind, k, p.fail(fmt.Sprintf("Unsupported import attribute '%s' on '%s'.", key, specifier), keyTok.start)
		case value != jsonAttributeValue:
			return kind, k, p.fail(fmt.Sprintf("Unsupported import attribute 'type: %s' on '%s'.", value, specifier), keyTok.start)
		}
		seen[key] = true
		kind = ImportKindJSON
		k += 3
		if p.isPunct(k, ",") {
			k++
		} else if !p.isPunct(k, "}") {
			return kind, k, p.unexpected(k)
		}
	}
	return kind, k + 1, nil
}

// parseExport parses the export declaration at index i.
func (p *parsedModule) parseExport(i int) (*moduleDecl, int, *ModuleError) {
	exportTok := p.tokens[i]
	j := i + 1
	keywordOnly := &moduleDecl{kind: declExportKeyword, start: exportTok.start, end: exportTok.end, semicolonAt: -1}

	switch {
	case p.isPunct(j, "*") || p.isPunct(j, "{"):
		return p.parseExportClause(i, j, false)
	case p.typescript && p.isIdent(j, "type") && (p.isPunct(j+1, "{") || p.isPunct(j+1, "*")):
		return p.parseExportClause(i, j+1, true)
	case p.isIdent(j, "default"):
		return p.parseExportDefault(i, j+1)
	case p.isIdent(j, "const") && p.isIdent(j+1, "enum"):
		return keywordOnly, j, nil
	case p.isIdent(j, "const") || p.isIdent(j, "let") || p.isIdent(j, "var"):
		names := p.declaredNames(j + 1)
		return p.bindingExport(exportTok, names), j, nil
	case p.isIdent(j, "function") || (p.isIdent(j, "async") && p.isIdent(j+1, "function")):
		return p.bindingExport(exportTok, p.functionName(j)), j, nil
	case p.isIdent(j, "class") || (p.isIdent(j, "abstract") && p.isIdent(j+1, "class")):
		return p.bindingExport(exportTok, p.className(j)), j, nil
	case p.at(j).kind == tokIdent:
		// TypeScript declarations (type, interface, enum, namespace, declare, import-equals) keep their own text.
		return keywordOnly, j, nil
	default:
		return nil, j, nil
	}
}

// bindingExport builds the declaration for export const|let|var|function|class, which only drops the export
// keyword and exports each declared name under itself.
func (p *parsedModule) bindingExport(exportTok token, names []string) *moduleDecl {
	decl := &moduleDecl{kind: declExportBinding, start: exportTok.start, end: exportTok.end, semicolonAt: -1}
	for _, name := range names {
		decl.exports = append(decl.exports, exportEntry{exported: name, local: name})
	}
	return decl
}

// parseExportClause parses export * [as ns] from "m" and export { ... } [from "m"] starting at index j.
// forcedType marks an export type clause.
func (p *parsedModule) parseExportClause(i, j int, forcedType bool) (*moduleDecl, int, *ModuleError) {
	// Start the declaration at the export keyword and assume it names a source.
	decl := &moduleDecl{start: p.tokens[i].start, semicolonAt: -1, typeOnly: forcedType}
	hasSource := true

	// Parse the star or the specifier list.
	if p.isPunct(j, "*") {
		decl.kind = declExportAll
		j++
		if p.isIdent(j, "as") {
			alias := p.at(j + 1)
			if !isNameToken(alias) {
				return nil, j, p.unexpected(j + 1)
			}
			decl.namespaceAs = moduleExportName(alias)
			j += 2
		}
	} else {
		entries, next, err := p.parseSpecifierList(j)
		if err != nil {
			return nil, j, err
		}
		decl.exports = entries
		allTypes := len(entries) > 0
		for _, entry := range entries {
			allTypes = allTypes && entry.typeOnly
		}
		if p.typescript && allTypes {
			decl.typeOnly = true
		}
		j = next
		hasSource = p.isIdent(j, "from")
		decl.kind = declExportFrom
		if !hasSource {
			decl.kind = declExportLocal
		}
	}

	// Parse the source and its attributes.
	if hasSource {
		if !p.isIdent(j, "from") || p.at(j+1).kind != tokString {
			return nil, j, p.unexpected(j)
		}
		decl.specifier = unquoteJS(p.at(j + 1).text)
		kind, next, err := p.parseAttributes(j+2, decl.specifier)
		if err != nil {
			return nil, j, err
		}
		decl.importKind = kind
		j = next
	}
	j = p.skipSemicolon(j)
	decl.end = p.at(j - 1).end

	// A JSON module has only a default export to re-export by name; export * simply re-exports nothing.
	if decl.importKind == ImportKindJSON {
		for _, entry := range decl.exports {
			if entry.local != defaultExportName && !(p.typescript && entry.typeOnly) {
				return nil, j, p.fail(jsonExportMissing(decl.specifier, entry.local), entry.offset)
			}
		}
	}
	return decl, j, nil
}

// parseExportDefault parses what follows export default, starting at index k.
func (p *parsedModule) parseExportDefault(i, k int) (*moduleDecl, int, *ModuleError) {
	// Begin a declaration spanning from the export keyword to its target.
	exportTok := p.tokens[i]
	target := p.at(k)
	decl := &moduleDecl{start: exportTok.start, end: target.start, semicolonAt: -1}

	// export default interface is a TypeScript declaration whose keywords alone are dropped.
	if p.typescript && isIdentToken(target, "interface") {
		decl.kind = declExportKeyword
		return decl, k, nil
	}

	// Classify the target as a function or class and find its name, or treat
	// anything else as an expression.
	isFunction := p.isIdent(k, "function") || (p.isIdent(k, "async") && p.isIdent(k+1, "function") && !p.asiBreak(target, p.at(k+1)))
	isClass := p.isIdent(k, "class") || (p.isIdent(k, "abstract") && p.isIdent(k+1, "class"))
	var names []string
	switch {
	case isFunction:
		names = p.functionName(k)
	case isClass:
		names = p.className(k)
	default:
		decl.kind = declExportDefaultExpr
		return decl, k, nil
	}

	// A named function or class keeps its declaration; an anonymous one becomes an assigned expression.
	if len(names) == 1 {
		decl.kind = declExportDefaultNamed
		decl.exports = []exportEntry{{exported: defaultExportName, local: names[0]}}
		return decl, k, nil
	}
	decl.kind = declExportDefaultExpr
	decl.semicolonAt = p.declarationEnd(k)
	return decl, k, nil
}

// functionName returns the name of the function declaration whose async or function keyword is at index k.
func (p *parsedModule) functionName(k int) []string {
	// Skip the async and function keywords and a generator star, then take the
	// name if there is one.
	if p.isIdent(k, "async") {
		k++
	}
	k++
	if p.isPunct(k, "*") {
		k++
	}
	if name := p.at(k); name.kind == tokIdent {
		return []string{name.text}
	}
	return nil
}

// className returns the name of the class declaration whose abstract or class keyword is at index k.
func (p *parsedModule) className(k int) []string {
	if p.isIdent(k, "abstract") {
		k++
	}
	name := p.at(k + 1)
	if name.kind == tokIdent && name.text != "extends" && name.text != "implements" {
		return []string{name.text}
	}
	return nil
}

// declarationEnd returns the byte offset just past the body of the function or class declaration starting at
// index k: the first top-level brace after its parameters or heritage, matched to its close.
func (p *parsedModule) declarationEnd(k int) int {
	sawParams := false
	isFunction := !p.isIdent(k, "class") && !p.isIdent(k, "abstract")
	for j := k; j < len(p.tokens); j++ {
		switch {
		case p.isPunct(j, "{") && (sawParams || !isFunction):
			return p.at(p.matching(j)).end
		case p.isPunct(j, "(") || p.isPunct(j, "[") || p.isPunct(j, "{"):
			if p.isPunct(j, "(") {
				sawParams = true
			}
			j = p.matching(j)
		}
	}
	return len(p.code)
}

// matching returns the index of the delimiter that closes the one at index k.
func (p *parsedModule) matching(k int) int {
	depth := 0
	for j := k; j < len(p.tokens); j++ {
		if p.tokens[j].kind != tokPunct {
			continue
		}
		switch p.tokens[j].text {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return len(p.tokens) - 1
}

// skipExpression returns the index of the token that ends the expression starting at index k: a comma or
// semicolon at its own depth, a delimiter closing an enclosing one, a line break that ends the statement or,
// when stopAtEquals is set, an equals sign. With stopAtEquals the tokens are a type annotation, whose type
// arguments may hold commas.
func (p *parsedModule) skipExpression(k int, stopAtEquals bool) int {
	start := k
	angles := 0
	for k < len(p.tokens) {
		tok := p.tokens[k]
		if k > start && p.asiBreak(p.tokens[k-1], tok) {
			return k
		}
		if tok.kind == tokPunct {
			switch tok.text {
			case "(", "[", "{":
				k = p.matching(k) + 1
				continue
			case "<":
				if stopAtEquals {
					angles++
				}
			case ">":
				if stopAtEquals && angles > 0 {
					angles--
				}
			case ",":
				if angles == 0 {
					return k
				}
			case ")", "]", "}", ";":
				return k
			case "=":
				if stopAtEquals {
					return k
				}
			}
		}
		k++
	}
	return k
}

// declaredNames returns every name the declarators of a const, let or var declaration bind, starting with the
// first declarator at index k.
func (p *parsedModule) declaredNames(k int) []string {
	var names []string
	for k < len(p.tokens) {
		bound, next := p.patternNames(k)
		names = append(names, bound...)
		k = next
		if p.isPunct(k, "!") {
			k++
		}
		if p.isPunct(k, ":") {
			k = p.skipExpression(k+1, true)
		}
		if p.isPunct(k, "=") {
			k = p.skipExpression(k+1, false)
		}
		if !p.isPunct(k, ",") {
			break
		}
		k++
	}
	return names
}

// patternNames returns the names a binding pattern at index k binds and the index after the pattern.
func (p *parsedModule) patternNames(k int) ([]string, int) {
	tok := p.at(k)
	switch {
	case tok.kind == tokIdent:
		return []string{tok.text}, k + 1
	case isPunctToken(tok, "{"):
		return p.objectPatternNames(k)
	case isPunctToken(tok, "["):
		return p.arrayPatternNames(k)
	default:
		return nil, k + 1
	}
}

// objectPatternNames returns the names an object pattern at index k binds and the index after it.
func (p *parsedModule) objectPatternNames(k int) ([]string, int) {
	var names []string
	j := k + 1
	for j < len(p.tokens) && !p.isPunct(j, "}") {
		before := j
		switch {
		case p.isPunct(j, "..."):
			bound, next := p.patternNames(j + 1)
			names, j = append(names, bound...), next
		case p.isPunct(j, "["):
			j = p.matching(j) + 1
			if p.isPunct(j, ":") {
				bound, next := p.patternNames(j + 1)
				names, j = append(names, bound...), next
			}
		case p.isPunct(j+1, ":"):
			bound, next := p.patternNames(j + 2)
			names, j = append(names, bound...), next
		default:
			if p.at(j).kind == tokIdent {
				names = append(names, p.at(j).text)
			}
			j++
		}
		if p.isPunct(j, "=") {
			j = p.skipExpression(j+1, false)
		}
		if p.isPunct(j, ",") {
			j++
		}
		if j == before {
			j++
		}
	}
	return names, j + 1
}

// arrayPatternNames returns the names an array pattern at index k binds and the index after it.
func (p *parsedModule) arrayPatternNames(k int) ([]string, int) {
	var names []string
	j := k + 1
	for j < len(p.tokens) && !p.isPunct(j, "]") {
		before := j
		if p.isPunct(j, ",") {
			j++
			continue
		}
		if p.isPunct(j, "...") {
			j++
		}
		bound, next := p.patternNames(j)
		names, j = append(names, bound...), next
		if p.isPunct(j, "=") {
			j = p.skipExpression(j+1, false)
		}
		if p.isPunct(j, ",") {
			j++
		}
		if j == before {
			j++
		}
	}
	return names, j + 1
}

// ---------------------------------------------------------------------------
// Lowering
// ---------------------------------------------------------------------------

// sourceEdit replaces a byte range of the original source.
type sourceEdit struct {
	start, end int
	text       string
}

// lowerer accumulates the edits and prologue statements that lower one module.
type lowerer struct {
	module        *parsedModule
	kind          LowerKind
	depHasTLA     func(specifier string) bool
	prefix        string
	exportsVar    string
	defaultVar    string
	nextVar       int
	edits         []sourceEdit
	getters       []string
	loads         []string
	starReexports []string
	staticImports []string
	usesDefault   bool
	hasExports    bool
}

// newLowerer prepares a lowerer whose helper bindings cannot collide with any identifier in the source.
func newLowerer(module *parsedModule, kind LowerKind, depHasTLA func(string) bool) *lowerer {
	prefix := PickPrefix(module.code)
	exportsVar := exportsParam
	if kind.IsEntry {
		exportsVar = prefix + "e"
	}
	return &lowerer{
		module:     module,
		kind:       kind,
		depHasTLA:  depHasTLA,
		prefix:     prefix,
		exportsVar: exportsVar,
		defaultVar: prefix + "d",
	}
}

// moduleVar returns a fresh helper binding for a loaded module namespace.
func (l *lowerer) moduleVar() string {
	name := l.prefix + u32ToString(uint32(l.nextVar))
	l.nextVar++
	return name
}

// blank replaces a span with spaces of the same UTF-16 width, keeping its newlines.
func (l *lowerer) blank(start, end int) {
	var text strings.Builder
	for _, r := range l.module.code[start:end] {
		if r == '\n' {
			text.WriteByte('\n')
		} else {
			text.WriteString(strings.Repeat(" ", utf16.RuneLen(r)))
		}
	}
	l.edits = append(l.edits, sourceEdit{start: start, end: end, text: text.String()})
}

// getter exports name as a live binding reading value.
func (l *lowerer) getter(name, value string) {
	l.getters = append(l.getters, fmt.Sprintf(
		"Object.defineProperty(%s,%s,{enumerable:true,get(){return %s;}});", l.exportsVar, quoteJS(name), value))
	l.hasExports = true
}

// loadCall returns the runtime call that loads specifier, awaited when this module and the dependency are
// both asynchronous.
func (l *lowerer) loadCall(specifier string, kind ImportKind) string {
	// Build the require call with the import kind label, awaited when both this module and the dependency are asynchronous.
	label := importKindLabelJS
	if kind == ImportKindJSON {
		label = importKindLabelJSON
	}
	call := fmt.Sprintf("%s(%s,%s,%s)", requireCall, quoteJS(l.module.name), quoteJS(specifier), quoteJS(label))
	if kind != ImportKindJSON && l.kind.HasTLA && l.depHasTLA != nil && l.depHasTLA(specifier) {
		call = "await " + call
	}
	return call
}

// load records the load of a declaration's source into a fresh namespace binding and returns its name.
func (l *lowerer) load(decl *moduleDecl) string {
	moduleVar := l.moduleVar()
	l.loads = append(l.loads, fmt.Sprintf("const %s=%s;", moduleVar, l.loadCall(decl.specifier, decl.importKind)))
	l.staticImports = append(l.staticImports, decl.specifier)
	return moduleVar
}

// collect turns every declaration and dynamic import into edits, getters and loads.
func (l *lowerer) collect() {
	if l.module.hashbangEnd > 0 {
		l.blank(0, l.module.hashbangEnd)
	}
	for index := range l.module.decls {
		decl := &l.module.decls[index]
		switch decl.kind {
		case declImport:
			l.lowerImport(decl)
		case declExportFrom:
			l.blank(decl.start, decl.end)
			if !decl.typeOnly {
				moduleVar := l.load(decl)
				for _, entry := range decl.exports {
					if !entry.typeOnly {
						l.getter(entry.exported, PropertyAccess(moduleVar, entry.local))
					}
				}
			}
		case declExportAll:
			l.blank(decl.start, decl.end)
			if !decl.typeOnly {
				moduleVar := l.load(decl)
				if decl.namespaceAs != "" {
					l.getter(decl.namespaceAs, moduleVar)
				} else {
					l.starReexports = append(l.starReexports, moduleVar)
					l.hasExports = true
				}
			}
		case declExportLocal:
			l.blank(decl.start, decl.end)
			if !decl.typeOnly {
				for _, entry := range decl.exports {
					if !entry.typeOnly {
						l.getter(entry.exported, entry.local)
					}
				}
			}
		case declExportBinding, declExportDefaultNamed:
			l.blank(decl.start, decl.end)
			for _, entry := range decl.exports {
				l.getter(entry.exported, entry.local)
			}
		case declExportDefaultExpr:
			l.lowerDefaultExpression(decl)
		case declExportKeyword:
			l.blank(decl.start, decl.end)
		}
	}
	l.lowerDynamicImports()
}

// lowerImport removes an import declaration and binds each imported name in the prologue.
func (l *lowerer) lowerImport(decl *moduleDecl) {
	// Blank out the declaration, and stop there for a type-only import, which
	// binds nothing at run time.
	l.blank(decl.start, decl.end)
	if decl.typeOnly {
		return
	}

	// Collect the bindings that exist at run time.
	var bindings []string
	var moduleVar string
	for _, binding := range decl.bindings {
		if binding.typeOnly {
			continue
		}
		if moduleVar == "" {
			moduleVar = l.load(decl)
		}
		access := moduleVar
		if !binding.namespace {
			access = PropertyAccess(moduleVar, binding.imported)
		}
		bindings = append(bindings, binding.local+"="+access)
	}

	// A declaration without value bindings still loads its module for its side effects.
	if moduleVar == "" {
		l.loads = append(l.loads, l.loadCall(decl.specifier, decl.importKind)+";")
		l.staticImports = append(l.staticImports, decl.specifier)
		return
	}
	l.loads = append(l.loads, "const "+strings.Join(bindings, ",")+";")
}

// lowerDefaultExpression turns export default <expression> into an assignment to the default helper, padded
// so the expression keeps its column.
func (l *lowerer) lowerDefaultExpression(decl *moduleDecl) {
	// Register the default export as a getter on the helper variable.
	l.usesDefault = true
	l.getter(defaultExportName, l.defaultVar)

	// Build the assignment padded with spaces on one line, or with the same
	// newlines and last line width on several, so the expression keeps its place.
	assignment := l.defaultVar + "="
	replaced := l.module.code[decl.start:decl.end]
	newlines := strings.Count(replaced, "\n")
	var text string
	if newlines == 0 {
		text = assignment + strings.Repeat(" ", max(0, utf16Width(replaced)-len(assignment)))
	} else {
		lastLine := replaced[strings.LastIndexByte(replaced, '\n')+1:]
		text = assignment + strings.Repeat("\n", newlines) + strings.Repeat(" ", utf16Width(lastLine))
	}

	// Replace the declaration with the assignment and keep its original semicolon.
	l.edits = append(l.edits, sourceEdit{start: decl.start, end: decl.end, text: text})
	if decl.semicolonAt >= 0 {
		l.edits = append(l.edits, sourceEdit{start: decl.semicolonAt, end: decl.semicolonAt, text: ";"})
	}
}

// lowerDynamicImports rewrites each import( into a call on the runtime naming this module as the referrer.
func (l *lowerer) lowerDynamicImports() {
	for _, call := range l.module.scope.dynamicImports {
		keyword, paren := call[0], call[1]
		newlines := strings.Count(l.module.code[keyword.start:paren.end], "\n")
		text := dynamicImportCall + "(" + quoteJS(l.module.name) + "," + strings.Repeat("\n", newlines)
		l.edits = append(l.edits, sourceEdit{start: keyword.start, end: paren.end, text: text})
	}
}

// finish applies the edits and wraps the body with its single-line prologue.
func (l *lowerer) finish() LoweredModule {
	// Apply the edits to the source and start the output.
	body := applySourceEdits(l.module.code, l.edits)
	var out strings.Builder

	// The prologue opens the module factory or entry program on one line.
	if l.kind.IsEntry {
		out.WriteString(useStrictDirective)
	} else {
		out.WriteString("(")
		if l.kind.HasTLA {
			out.WriteString("async ")
		}
		out.WriteString("function(" + runtimeParam + ", " + exportsParam + ") {" + useStrictDirective)
	}
	if l.usesDefault {
		out.WriteString("let " + l.defaultVar + ";")
	}
	if l.kind.IsEntry && l.hasExports {
		out.WriteString("const " + l.exportsVar + "=Object.create(null);")
	}
	for _, getter := range l.getters {
		out.WriteString(getter)
	}
	for _, load := range l.loads {
		out.WriteString(load)
	}
	if len(l.starReexports) > 0 {
		out.WriteString(fmt.Sprintf("%s(%s,[%s]);", reexportAllCall, l.exportsVar, strings.Join(l.starReexports, ",")))
	}
	out.WriteString("\n")

	// The body follows with its lines intact; a module closes its factory and an entry returns its exports.
	out.WriteString(body)
	if l.kind.IsEntry {
		if l.hasExports && !l.module.scope.hasReturn {
			out.WriteString("\nreturn " + l.exportsVar + ";")
		}
	} else {
		out.WriteString("\n});")
	}
	return LoweredModule{Code: out.String(), PrologueLines: 1, StaticImports: l.staticImports}
}

// applySourceEdits applies non-overlapping edits from the end of the source backwards in O(n) time.
func applySourceEdits(code string, edits []sourceEdit) string {
	// Return the code as it is when there are no edits.
	if len(edits) == 0 {
		return code
	}

	// Sort descending and retain non-overlapping edits matching backward application order.
	sort.SliceStable(edits, func(a, b int) bool {
		if edits[a].start != edits[b].start {
			return edits[a].start > edits[b].start
		}
		return edits[a].end > edits[b].end
	})
	kept := make([]sourceEdit, 0, len(edits))
	floor := len(code) + 1
	for _, change := range edits {
		start := runeBoundary(code, change.start)
		end := max(start, runeBoundary(code, change.end))
		if end > floor {
			continue
		}
		kept = append(kept, sourceEdit{start: start, end: end, text: change.text})
		floor = start
	}

	// Assemble the result in one forward pass over kept edits.
	var out strings.Builder
	out.Grow(len(code))
	cursor := 0
	for i := len(kept) - 1; i >= 0; i-- {
		change := kept[i]
		out.WriteString(code[cursor:change.start])
		out.WriteString(change.text)
		cursor = change.end
	}
	out.WriteString(code[cursor:])
	return out.String()
}
