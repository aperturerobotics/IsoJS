package syntax

// ClassElem represents a single member of a class body.
type ClassElem struct {
	// Kind is the member category.
	Kind ClassElemKind
	// Key is the member key, or nil for static blocks and index signatures.
	Key Expr
	// Computed reports whether the key is a bracketed expression.
	Computed bool
	// Static reports whether the member is static.
	Static bool
	// Private reports whether the member name is a private name.
	Private bool
	// Abstract reports whether the member is abstract.
	Abstract bool
	// Declare reports whether this is a TypeScript ambient field.
	Declare bool
	// Decorated reports whether the member has decorators.
	Decorated bool
	// Func is the function of a method, constructor, getter or setter.
	Func *FuncNode
	// Value is the initializer of a field, or nil.
	Value Expr
	// StaticBody is the body of a static initialization block.
	StaticBody *BlockStmt
	// KeyStart is the source offset where the key begins.
	KeyStart uint32
	// Span is the source range covered by the node.
	Span Span
}
