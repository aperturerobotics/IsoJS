package compiler

// TrailingExprSpan parses source as a script and reports the span of its last
// top-level statement when that statement is an expression statement, so a
// REPL can capture the statement's completion value. It reports false when
// source does not parse or ends with any other statement; the parse runs only
// the grammar, without the early errors or scope analysis Compile applies.
func TrailingExprSpan(source string) (Span, bool) {
	// Parse the program and give up on a syntax error or an empty body.
	if isBlankSource(source) {
		return Span{}, false
	}
	ast, err := newParser(source, false, false, false).parseProgram()
	if err != nil || len(ast.Body) == 0 {
		return Span{}, false
	}

	// Accept only an expression statement as the last statement.
	st, ok := ast.Body[len(ast.Body)-1].(*ExprStmt)
	if !ok {
		return Span{}, false
	}
	return st.Sp, true
}
