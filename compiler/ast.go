package compiler

// Span represents a byte range [Start, End) in the source string.
type Span struct {
	Start uint32
	End   uint32
}

// Node is implemented by all AST nodes.
type Node interface {
	Span() Span
}

// Stmt is implemented by all statement AST nodes.
type Stmt interface {
	Node
	stmtNode()
}

// Expr is implemented by all expression AST nodes.
type Expr interface {
	Node
	exprNode()
}

// Pattern is implemented by all binding pattern AST nodes.
type Pattern interface {
	Node
	patternNode()
}

// --- Statements ---

type VarKind uint8

const (
	VarKindVar VarKind = iota
	VarKindLet
	VarKindConst
)

type ClassMemberKind uint8

const (
	ClassMethod ClassMemberKind = iota
	ClassGetter
	ClassSetter
	ClassField
	ClassStaticBlock
)

// --- Patterns ---

// --- Expressions ---

type ObjPropKind uint8

const (
	ObjPropInit ObjPropKind = iota
	ObjPropMethod
	ObjPropGet
	ObjPropSet
	ObjPropSpread
)

// unwrapParens strips surrounding parenthesized wrappers from e.
func unwrapParens(e Expr) Expr {
	for {
		p, ok := e.(*ParenExpr)
		if !ok {
			return e
		}
		e = p.Expr
	}
}
