package compiler

// lexFate is how oxc's parser fails after a lexer error that ended the
// input, which decides where the error stands among the parser's
// recoverable errors. oxc lists a lexer error before every parser error,
// unless the parser's first failure after it is at an operand, binding or
// property name that starts at the end: oxc's set_unexpected then takes
// the error as its fatal error, which follows the recoverable errors.
type lexFate uint8

const (
	// lexUnfailed is no parser failure since the lexer error.
	lexUnfailed lexFate = iota
	// lexPopped is a first failure where set_unexpected takes the error.
	lexPopped
	// lexFailed is a first failure anywhere else; the error stays first.
	lexFailed
)
