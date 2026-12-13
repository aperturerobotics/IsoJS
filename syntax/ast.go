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
	// GetSpan returns the source range covered by the node.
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
	// Source is the full source text the program was parsed from.
	Source string
	// Body lists the top-level statements.
	Body []Stmt
	// ScopeID is the lexical scope the node introduces.
	ScopeID ScopeID
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *Program) GetSpan() Span { return n.Span }

// VarKind classifies a variable declaration (var, let, const).
type VarKind uint8

const (
	// VarKindVar is a var declaration.
	VarKindVar VarKind = iota
	// VarKindLet is a let declaration.
	VarKindLet
	// VarKindConst is a const declaration.
	VarKindConst
)

// ---------- Expressions ----------

// PropKind classifies an object literal property.
type PropKind uint8

const (
	// PropInit is a key: value property.
	PropInit PropKind = iota
	// PropGet is a getter property.
	PropGet
	// PropSet is a setter property.
	PropSet
	// PropMethod is a method property.
	PropMethod
	// PropSpread is a spread property.
	PropSpread
)

// ---------- Patterns ----------

// ---------- Classes ----------

// ClassElemKind classifies a member inside a class body.
type ClassElemKind uint8

const (
	// ClassMethodKind is an ordinary method.
	ClassMethodKind ClassElemKind = iota
	// ClassConstructorKind is the constructor.
	ClassConstructorKind
	// ClassGetterKind is a getter.
	ClassGetterKind
	// ClassSetterKind is a setter.
	ClassSetterKind
	// ClassFieldKind is a field declaration.
	ClassFieldKind
	// ClassStaticBlockKind is a static initialization block.
	ClassStaticBlockKind
	// ClassIndexSigKind is a TypeScript index signature.
	ClassIndexSigKind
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
