package compiler

// ClassMember is the AST node for a class member.
type ClassMember struct {
	// Sp is the source span of the node.
	Sp Span
	// Kind classifies the node as one of the ClassMemberKind values.
	Kind ClassMemberKind
	// Static reports whether the member is static.
	Static bool
	// Computed reports whether the key is a computed expression.
	Computed bool
	// Private reports whether the member name is private.
	Private bool
	// Key is the key expression.
	Key Expr
	// KeyName is the static key name when the key is not computed.
	KeyName string
	// Value is the value expression.
	Value Expr
	// Method is the function expression for method kinds.
	Method *FuncExpr
	// StaticBody is the block of a static initialization block.
	StaticBody *BlockStmt
	// Declare reports whether this is a TypeScript ambient declaration.
	Declare bool
	// Abstract reports whether this is a TypeScript abstract declaration.
	Abstract bool
	// AutoAccessor reports a field declared with the accessor keyword,
	// which psychoscript refuses when the class is defined.
	AutoAccessor bool

	// sym is one plus the computed-key or private symbol ID, or zero.
	sym uint32
	// scopeID is one plus the initializer scope ID, or zero when unset.
	scopeID int32
}

// Span returns the source span of the member.
func (m *ClassMember) Span() Span { return m.Sp }
