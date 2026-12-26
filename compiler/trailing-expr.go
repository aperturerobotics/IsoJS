package compiler

import "context"

// TrailingExprSpan parses source as a script and reports the span of its last
// top-level statement when that statement is an expression statement, so a
// REPL can capture the statement's completion value. It reports false when
// source does not parse or ends with any other statement; the parse runs only
// the grammar, without the early errors or scope analysis Compile applies.
func TrailingExprSpan(source string) (Span, bool) {
	sp, ok, _ := TrailingExprSpanContext(context.Background(), source)
	return sp, ok
}

// TrailingExprSpanContext is TrailingExprSpan under ctx. Once ctx ends, the
// parse stops and the error is ctx's own, which is the only error it returns.
func TrailingExprSpanContext(ctx context.Context, source string) (Span, bool, error) {
	// Parse the program and give up on a syntax error or an empty body.
	ast, err := parseScript(ctx, source)
	if ast == nil || len(ast.Body) == 0 {
		return Span{}, false, err
	}

	// Accept only an expression statement as the last statement.
	st, ok := ast.Body[len(ast.Body)-1].(*ExprStmt)
	if !ok {
		return Span{}, false, nil
	}
	return st.Sp, true, nil
}
