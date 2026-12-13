package syntax

// ScopeID identifies a lexical scope in a Scoping table.
type ScopeID int32

// SymbolID identifies a declared binding in a Scoping table.
type SymbolID int32

// NoSymbol indicates an unresolved (global) identifier or absent binding.
const NoSymbol SymbolID = -1

// NoScope indicates the absence of an enclosing scope.
const NoScope ScopeID = -1

// Node is implemented by all AST nodes.
type Node interface {
	GetSpan() Span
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

// Pat is implemented by all binding/destructuring pattern AST nodes.
type Pat interface {
	Node
	patNode()
}

// Program is the root AST node of a parsed JavaScript or TypeScript file.
type Program struct {
	Source  string
	Body    []Stmt
	ScopeID ScopeID
	Span    Span
}

func (n *Program) GetSpan() Span { return n.Span }

// VarKind classifies a variable declaration (var, let, const).
type VarKind uint8

const (
	VarKindVar VarKind = iota
	VarKindLet
	VarKindConst
)

// ---------- Expressions ----------

// PropKind classifies an object literal property.
type PropKind uint8

const (
	PropInit PropKind = iota
	PropGet
	PropSet
	PropMethod
	PropSpread
)

// ---------- Patterns ----------

// ---------- Classes ----------

// ClassElemKind classifies a member inside a class body.
type ClassElemKind uint8

const (
	ClassMethodKind ClassElemKind = iota
	ClassConstructorKind
	ClassGetterKind
	ClassSetterKind
	ClassFieldKind
	ClassStaticBlockKind
	ClassIndexSigKind // TypeScript erased index signature
)

// WithoutParens strips outer ParenExpr wrappers from e.
func WithoutParens(e Expr) Expr {
	for {
		p, ok := e.(*ParenExpr)
		if !ok {
			return e
		}
		e = p.Expr
	}
}
