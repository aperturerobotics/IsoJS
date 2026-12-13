// Package syntax implements a JavaScript and erasable TypeScript lexer, parser, AST,
// and lexical scope analyzer.
package syntax

// Span represents a [Start, End) byte range in the source text.
type Span struct {
	Start uint32
	End   uint32
}

// TokenKind identifies the lexical category of a Token.
type TokenKind uint16

const (
	TokEOF TokenKind = iota
	TokIllegal

	// Identifiers and literals
	TokIdent
	TokPrivateIdent // #name
	TokNumber
	TokBigInt
	TokString
	TokRegExp
	TokNoSubTemplate // template literal without substitutions
	TokTemplateHead  // template literal head up to $ {
	TokTemplateMid   // template literal middle }...$ {
	TokTemplateTail  // template literal tail }...

	// Keywords
	TokAwait
	TokBreak
	TokCase
	TokCatch
	TokClass
	TokConst
	TokContinue
	TokDebugger
	TokDefault
	TokDelete
	TokDo
	TokElse
	TokEnum
	TokExport
	TokExtends
	TokFalse
	TokFinally
	TokFor
	TokFunction
	TokIf
	TokImport
	TokIn
	TokInstanceof
	TokLet
	TokNew
	TokNull
	TokReturn
	TokSuper
	TokSwitch
	TokThis
	TokThrow
	TokTrue
	TokTry
	TokTypeof
	TokVar
	TokVoid
	TokWhile
	TokWith
	TokYield

	// Punctuation & delimiters
	TokLParen    // (
	TokRParen    // )
	TokLBrace    // {
	TokRBrace    // }
	TokLBracket  // [
	TokRBracket  // ]
	TokDot       // .
	TokDotDotDot // ...
	TokSemi      // ;
	TokComma     // ,
	TokColon     // :
	TokQuestion  // ?
	TokQDot      // ?.
	TokArrow     // =>
	TokAt        // @

	// Operators
	TokPlus         // +
	TokMinus        // -
	TokStar         // *
	TokStarStar     // **
	TokSlash        // /
	TokPercent      // %
	TokPlusPlus     // ++
	TokMinusMinus   // --
	TokLt           // <
	TokLtEq         // <=
	TokGt           // >
	TokGtEq         // >=
	TokEqEq         // ==
	TokBangEq       // !=
	TokEqEqEq       // ===
	TokBangEqEq     // !==
	TokLtLt         // <<
	TokGtGt         // >>
	TokGtGtGt       // >>>
	TokAmp          // &
	TokPipe         // |
	TokCaret        // ^
	TokBang         // !
	TokTilde        // ~
	TokAmpAmp       // &&
	TokPipePipe     // ||
	TokQuestionQ    // ??
	TokAssign       // =
	TokPlusAssign   // +=
	TokMinusAssign  // -=
	TokStarAssign   // *=
	TokStarStarEq   // **=
	TokSlashAssign  // /=
	TokPercentEq    // %=
	TokLtLtAssign   // <<=
	TokGtGtAssign   // >>=
	TokGtGtGtAssign // >>>=
	TokAmpAssign    // &=
	TokPipeAssign   // |=
	TokCaretAssign  // ^=
	TokAmpAmpEq     // &&=
	TokPipePipeEq   // ||=
	TokQuestionQEq  // ??=
)

// Token is a single lexical unit produced by the Lexer.
type Token struct {
	Kind      TokenKind
	Span      Span
	Raw       string // raw source slice
	Value     string // decoded identifier/string/cooked template value
	RawValue  string // raw template value (CRLF normalized)
	RegexPat  string // for TokRegExp
	RegexFlag string // for TokRegExp
	LineBreak bool   // true if a line terminator preceded this token
	Escaped   bool   // true if identifier contained a unicode escape
	HasOctal  bool   // true if template had invalid escape (cooked is undefined)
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
