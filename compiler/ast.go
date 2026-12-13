package compiler

// Span represents a byte range [Start, End) in the source string.
type Span struct {
	// Start is the byte offset of the first byte in the range.
	Start uint32
	// End is the byte offset just past the last byte in the range.
	End uint32
}

// Node is implemented by all AST nodes.
type Node interface {
	// Span returns the source range the node covers.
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

// VarKind distinguishes the keyword of a variable declaration.
type VarKind uint8

const (
	// VarKindVar is a var declaration, scoped to the function.
	VarKindVar VarKind = iota
	// VarKindLet is a let declaration, scoped to the block.
	VarKindLet
	// VarKindConst is a const declaration, scoped to the block and not reassignable.
	VarKindConst
)

// ClassMemberKind distinguishes the forms of a class body member.
type ClassMemberKind uint8

const (
	// ClassMethod is an ordinary method or constructor.
	ClassMethod ClassMemberKind = iota
	// ClassGetter is a get accessor.
	ClassGetter
	// ClassSetter is a set accessor.
	ClassSetter
	// ClassField is a field declaration with an optional initializer.
	ClassField
	// ClassStaticBlock is a static initialization block.
	ClassStaticBlock
)

// --- Patterns ---

// --- Expressions ---

// ObjPropKind distinguishes the forms of an object literal property.
type ObjPropKind uint8

const (
	// ObjPropInit is a key: value property or shorthand.
	ObjPropInit ObjPropKind = iota
	// ObjPropMethod is a method definition.
	ObjPropMethod
	// ObjPropGet is a get accessor.
	ObjPropGet
	// ObjPropSet is a set accessor.
	ObjPropSet
	// ObjPropSpread is a spread of another object.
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
