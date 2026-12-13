package syntax

// ClassElem represents a single member of a class body.
type ClassElem struct {
	Kind       ClassElemKind
	Key        Expr // nil for static blocks / index signatures
	Computed   bool
	Static     bool
	Private    bool
	Abstract   bool
	Declare    bool
	Decorated  bool
	Func       *FuncNode  // for methods, constructors, getters, setters
	Value      Expr       // for fields
	StaticBody *BlockStmt // for static blocks
	KeyStart   uint32
	Span       Span
}
