// Package syntax implements a JavaScript and erasable TypeScript lexer, parser, AST,
// and lexical scope analyzer.
package syntax

// TokenKind identifies the lexical category of a Token.
type TokenKind uint16

const (
	// TokEOF is the end of input marker.
	TokEOF TokenKind = iota
	// TokIllegal is a character sequence that is not a valid token.
	TokIllegal

	// Identifiers and literals

	// TokIdent is an identifier name.
	TokIdent
	// TokPrivateIdent is a private class member name written #name.
	TokPrivateIdent
	// TokNumber is a numeric literal.
	TokNumber
	// TokBigInt is a BigInt literal.
	TokBigInt
	// TokString is a string literal.
	TokString
	// TokRegExp is a regular expression literal.
	TokRegExp
	// TokNoSubTemplate is a template literal without substitutions.
	TokNoSubTemplate
	// TokTemplateHead is a template literal head up to the first substitution.
	TokTemplateHead
	// TokTemplateMid is a template literal middle between two substitutions.
	TokTemplateMid
	// TokTemplateTail is a template literal tail after the last substitution.
	TokTemplateTail

	// Keywords

	// TokAwait is the await keyword.
	TokAwait
	// TokBreak is the break keyword.
	TokBreak
	// TokCase is the case keyword.
	TokCase
	// TokCatch is the catch keyword.
	TokCatch
	// TokClass is the class keyword.
	TokClass
	// TokConst is the const keyword.
	TokConst
	// TokContinue is the continue keyword.
	TokContinue
	// TokDebugger is the debugger keyword.
	TokDebugger
	// TokDefault is the default keyword.
	TokDefault
	// TokDelete is the delete keyword.
	TokDelete
	// TokDo is the do keyword.
	TokDo
	// TokElse is the else keyword.
	TokElse
	// TokEnum is the enum keyword.
	TokEnum
	// TokExport is the export keyword.
	TokExport
	// TokExtends is the extends keyword.
	TokExtends
	// TokFalse is the false keyword.
	TokFalse
	// TokFinally is the finally keyword.
	TokFinally
	// TokFor is the for keyword.
	TokFor
	// TokFunction is the function keyword.
	TokFunction
	// TokIf is the if keyword.
	TokIf
	// TokImport is the import keyword.
	TokImport
	// TokIn is the in keyword.
	TokIn
	// TokInstanceof is the instanceof keyword.
	TokInstanceof
	// TokLet is the let keyword.
	TokLet
	// TokNew is the new keyword.
	TokNew
	// TokNull is the null keyword.
	TokNull
	// TokReturn is the return keyword.
	TokReturn
	// TokSuper is the super keyword.
	TokSuper
	// TokSwitch is the switch keyword.
	TokSwitch
	// TokThis is the this keyword.
	TokThis
	// TokThrow is the throw keyword.
	TokThrow
	// TokTrue is the true keyword.
	TokTrue
	// TokTry is the try keyword.
	TokTry
	// TokTypeof is the typeof keyword.
	TokTypeof
	// TokVar is the var keyword.
	TokVar
	// TokVoid is the void keyword.
	TokVoid
	// TokWhile is the while keyword.
	TokWhile
	// TokWith is the with keyword.
	TokWith
	// TokYield is the yield keyword.
	TokYield

	// Punctuation & delimiters

	// TokLParen is the ( token.
	TokLParen
	// TokRParen is the ) token.
	TokRParen
	// TokLBrace is the { token.
	TokLBrace
	// TokRBrace is the } token.
	TokRBrace
	// TokLBracket is the [ token.
	TokLBracket
	// TokRBracket is the ] token.
	TokRBracket
	// TokDot is the . token.
	TokDot
	// TokDotDotDot is the ... token.
	TokDotDotDot
	// TokSemi is the ; token.
	TokSemi
	// TokComma is the , token.
	TokComma
	// TokColon is the : token.
	TokColon
	// TokQuestion is the ? token.
	TokQuestion
	// TokQDot is the ?. token.
	TokQDot
	// TokArrow is the => token.
	TokArrow
	// TokAt is the @ token.
	TokAt

	// Operators

	// TokPlus is the + token.
	TokPlus
	// TokMinus is the - token.
	TokMinus
	// TokStar is the * token.
	TokStar
	// TokStarStar is the ** token.
	TokStarStar
	// TokSlash is the / token.
	TokSlash
	// TokPercent is the % token.
	TokPercent
	// TokPlusPlus is the ++ token.
	TokPlusPlus
	// TokMinusMinus is the -- token.
	TokMinusMinus
	// TokLt is the < token.
	TokLt
	// TokLtEq is the <= token.
	TokLtEq
	// TokGt is the > token.
	TokGt
	// TokGtEq is the >= token.
	TokGtEq
	// TokEqEq is the == token.
	TokEqEq
	// TokBangEq is the != token.
	TokBangEq
	// TokEqEqEq is the === token.
	TokEqEqEq
	// TokBangEqEq is the !== token.
	TokBangEqEq
	// TokLtLt is the << token.
	TokLtLt
	// TokGtGt is the >> token.
	TokGtGt
	// TokGtGtGt is the >>> token.
	TokGtGtGt
	// TokAmp is the & token.
	TokAmp
	// TokPipe is the | token.
	TokPipe
	// TokCaret is the ^ token.
	TokCaret
	// TokBang is the ! token.
	TokBang
	// TokTilde is the ~ token.
	TokTilde
	// TokAmpAmp is the && token.
	TokAmpAmp
	// TokPipePipe is the || token.
	TokPipePipe
	// TokQuestionQ is the ?? token.
	TokQuestionQ
	// TokAssign is the = token.
	TokAssign
	// TokPlusAssign is the += token.
	TokPlusAssign
	// TokMinusAssign is the -= token.
	TokMinusAssign
	// TokStarAssign is the *= token.
	TokStarAssign
	// TokStarStarEq is the **= token.
	TokStarStarEq
	// TokSlashAssign is the /= token.
	TokSlashAssign
	// TokPercentEq is the %= token.
	TokPercentEq
	// TokLtLtAssign is the <<= token.
	TokLtLtAssign
	// TokGtGtAssign is the >>= token.
	TokGtGtAssign
	// TokGtGtGtAssign is the >>>= token.
	TokGtGtGtAssign
	// TokAmpAssign is the &= token.
	TokAmpAssign
	// TokPipeAssign is the |= token.
	TokPipeAssign
	// TokCaretAssign is the ^= token.
	TokCaretAssign
	// TokAmpAmpEq is the &&= token.
	TokAmpAmpEq
	// TokPipePipeEq is the ||= token.
	TokPipePipeEq
	// TokQuestionQEq is the ??= token.
	TokQuestionQEq
)

// Token is a single lexical unit produced by the Lexer.
type Token struct {
	// Kind is the lexical category of the token.
	Kind TokenKind
	// Span is the source range covered by the node.
	Span Span
	// Raw is the source text of the token.
	Raw string
	// Value is the decoded identifier, string or cooked template value.
	Value string
	// RawValue is the raw template text with CRLF normalized.
	RawValue string
	// RegexPat is the pattern of a regular expression token.
	RegexPat string
	// RegexFlag is the flags of a regular expression token.
	RegexFlag string
	// LineBreak reports whether a line terminator preceded the token.
	LineBreak bool
	// Escaped reports whether the identifier contained a unicode escape.
	Escaped bool
	// HasOctal reports whether the template had an invalid escape.
	HasOctal bool
}

var keywords = map[string]TokenKind{
	"await":      TokAwait,
	"break":      TokBreak,
	"case":       TokCase,
	"catch":      TokCatch,
	"class":      TokClass,
	"const":      TokConst,
	"continue":   TokContinue,
	"debugger":   TokDebugger,
	"default":    TokDefault,
	"delete":     TokDelete,
	"do":         TokDo,
	"else":       TokElse,
	"enum":       TokEnum,
	"export":     TokExport,
	"extends":    TokExtends,
	"false":      TokFalse,
	"finally":    TokFinally,
	"for":        TokFor,
	"function":   TokFunction,
	"if":         TokIf,
	"import":     TokImport,
	"in":         TokIn,
	"instanceof": TokInstanceof,
	"let":        TokLet,
	"new":        TokNew,
	"null":       TokNull,
	"return":     TokReturn,
	"super":      TokSuper,
	"switch":     TokSwitch,
	"this":       TokThis,
	"throw":      TokThrow,
	"true":       TokTrue,
	"try":        TokTry,
	"typeof":     TokTypeof,
	"var":        TokVar,
	"void":       TokVoid,
	"while":      TokWhile,
	"with":       TokWith,
	"yield":      TokYield,
}

// IsKeyword reports whether k is a JavaScript keyword token.
func (k TokenKind) IsKeyword() bool {
	return k >= TokAwait && k <= TokYield
}

// IsAssignOp reports whether k is an assignment operator token.
func (k TokenKind) IsAssignOp() bool {
	return k >= TokAssign && k <= TokQuestionQEq
}
