package syntax

import "math/big"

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

// BlockStmt represents a "{ ... }" block statement.
type BlockStmt struct {
	Body    []Stmt
	ScopeID ScopeID
	Span    Span
}

func (n *BlockStmt) GetSpan() Span { return n.Span }
func (n *BlockStmt) stmtNode()     {}

// EmptyStmt represents a standalone semicolon.
type EmptyStmt struct {
	Span Span
}

func (n *EmptyStmt) GetSpan() Span { return n.Span }
func (n *EmptyStmt) stmtNode()     {}

// ExprStmt represents an expression evaluated as a statement.
type ExprStmt struct {
	Expr Expr
	Span Span
}

func (n *ExprStmt) GetSpan() Span { return n.Span }
func (n *ExprStmt) stmtNode()     {}

// VarDeclarator is one "id = init" entry in a VarDecl.
type VarDeclarator struct {
	ID   Pat
	Init Expr // nil if uninitialized
	Span Span
}

// VarDecl represents a var, let, or const declaration.
type VarDecl struct {
	Kind    VarKind
	Decls   []VarDeclarator
	Declare bool // TypeScript ambient declare
	Span    Span
}

func (n *VarDecl) GetSpan() Span { return n.Span }
func (n *VarDecl) stmtNode()     {}

// Param represents a single function parameter (which may have a default or rest).
type Param struct {
	Pat  Pat
	Rest bool
	Span Span
}

// FuncNode holds the shared fields of function declarations, expressions, and methods.
type FuncNode struct {
	ID          *IdentPat // nil if anonymous
	Params      []Param
	Body        *BlockStmt // nil for TS overload signatures
	Async       bool
	Generator   bool
	Declare     bool
	ScopeID     ScopeID
	BodyScopeID ScopeID
	Span        Span
}

func (n *FuncNode) GetSpan() Span { return n.Span }

// FuncDecl represents a function declaration statement.
type FuncDecl struct {
	Func *FuncNode
}

func (n *FuncDecl) GetSpan() Span { return n.Func.Span }
func (n *FuncDecl) stmtNode()     {}

// ClassDecl represents a class declaration statement.
type ClassDecl struct {
	Class *ClassNode
}

func (n *ClassDecl) GetSpan() Span { return n.Class.Span }
func (n *ClassDecl) stmtNode()     {}

// IfStmt represents an if/else statement.
type IfStmt struct {
	Test       Expr
	Consequent Stmt
	Alternate  Stmt // nil if no else
	Span       Span
}

func (n *IfStmt) GetSpan() Span { return n.Span }
func (n *IfStmt) stmtNode()     {}

// WhileStmt represents a while loop.
type WhileStmt struct {
	Test Expr
	Body Stmt
	Span Span
}

func (n *WhileStmt) GetSpan() Span { return n.Span }
func (n *WhileStmt) stmtNode()     {}

// DoWhileStmt represents a do-while loop.
type DoWhileStmt struct {
	Body Stmt
	Test Expr
	Span Span
}

func (n *DoWhileStmt) GetSpan() Span { return n.Span }
func (n *DoWhileStmt) stmtNode()     {}

// ForStmt represents a C-style for loop.
type ForStmt struct {
	InitDecl *VarDecl // mutually exclusive with InitExpr
	InitExpr Expr
	Test     Expr
	Update   Expr
	Body     Stmt
	ScopeID  ScopeID
	Span     Span
}

func (n *ForStmt) GetSpan() Span { return n.Span }
func (n *ForStmt) stmtNode()     {}

// ForInStmt represents a for-in loop.
type ForInStmt struct {
	LeftDecl *VarDecl
	LeftPat  Pat
	LeftExpr Expr
	Right    Expr
	Body     Stmt
	ScopeID  ScopeID
	Span     Span
}

func (n *ForInStmt) GetSpan() Span { return n.Span }
func (n *ForInStmt) stmtNode()     {}

// ForOfStmt represents a for-of or for-await-of loop.
type ForOfStmt struct {
	Await    bool
	LeftDecl *VarDecl
	LeftPat  Pat
	LeftExpr Expr
	Right    Expr
	Body     Stmt
	ScopeID  ScopeID
	Span     Span
}

func (n *ForOfStmt) GetSpan() Span { return n.Span }
func (n *ForOfStmt) stmtNode()     {}

// SwitchCase is one case or default branch in a SwitchStmt.
type SwitchCase struct {
	Test       Expr // nil for default
	Consequent []Stmt
	Span       Span
}

// SwitchStmt represents a switch statement.
type SwitchStmt struct {
	Discriminant Expr
	Cases        []SwitchCase
	ScopeID      ScopeID
	Span         Span
}

func (n *SwitchStmt) GetSpan() Span { return n.Span }
func (n *SwitchStmt) stmtNode()     {}

// CatchClause represents a catch clause of a try statement.
type CatchClause struct {
	Param   Pat // nil for optional catch binding
	Body    *BlockStmt
	ScopeID ScopeID
	Span    Span
}

// TryStmt represents a try/catch/finally statement.
type TryStmt struct {
	Block     *BlockStmt
	Handler   *CatchClause
	Finalizer *BlockStmt
	Span      Span
}

func (n *TryStmt) GetSpan() Span { return n.Span }
func (n *TryStmt) stmtNode()     {}

// ThrowStmt represents a throw statement.
type ThrowStmt struct {
	Arg  Expr
	Span Span
}

func (n *ThrowStmt) GetSpan() Span { return n.Span }
func (n *ThrowStmt) stmtNode()     {}

// ReturnStmt represents a return statement.
type ReturnStmt struct {
	Arg  Expr // nil if bare return
	Span Span
}

func (n *ReturnStmt) GetSpan() Span { return n.Span }
func (n *ReturnStmt) stmtNode()     {}

// BreakStmt represents a break statement.
type BreakStmt struct {
	Label string
	Span  Span
}

func (n *BreakStmt) GetSpan() Span { return n.Span }
func (n *BreakStmt) stmtNode()     {}

// ContinueStmt represents a continue statement.
type ContinueStmt struct {
	Label string
	Span  Span
}

func (n *ContinueStmt) GetSpan() Span { return n.Span }
func (n *ContinueStmt) stmtNode()     {}

// LabeledStmt represents a labeled statement.
type LabeledStmt struct {
	Label string
	Body  Stmt
	Span  Span
}

func (n *LabeledStmt) GetSpan() Span { return n.Span }
func (n *LabeledStmt) stmtNode()     {}

// DebuggerStmt represents a debugger statement.
type DebuggerStmt struct {
	Span Span
}

func (n *DebuggerStmt) GetSpan() Span { return n.Span }
func (n *DebuggerStmt) stmtNode()     {}

// WithStmt represents a with statement.
type WithStmt struct {
	Object Expr
	Body   Stmt
	Span   Span
}

func (n *WithStmt) GetSpan() Span { return n.Span }
func (n *WithStmt) stmtNode()     {}

// ImportDecl represents an ES/TS import statement.
type ImportDecl struct {
	TypeOnly bool
	Span     Span
}

func (n *ImportDecl) GetSpan() Span { return n.Span }
func (n *ImportDecl) stmtNode()     {}

// ExportDecl represents an ES/TS export statement.
type ExportDecl struct {
	TypeOnly bool
	Decl     Stmt // optional wrapped declaration
	Span     Span
}

func (n *ExportDecl) GetSpan() Span { return n.Span }
func (n *ExportDecl) stmtNode()     {}

// TSErasedStmt represents an erasable TypeScript declaration (type alias, interface, declare).
type TSErasedStmt struct {
	Kind string // "type", "interface", "declare"
	Span Span
}

func (n *TSErasedStmt) GetSpan() Span { return n.Span }
func (n *TSErasedStmt) stmtNode()     {}

// TSEnumDecl represents a TypeScript enum or const enum declaration.
type TSEnumDecl struct {
	Const   bool
	Declare bool
	Span    Span
}

func (n *TSEnumDecl) GetSpan() Span { return n.Span }
func (n *TSEnumDecl) stmtNode()     {}

// TSNamespaceDecl represents a TypeScript namespace or module declaration.
type TSNamespaceDecl struct {
	Declare  bool
	TypeOnly bool
	Span     Span
}

func (n *TSNamespaceDecl) GetSpan() Span { return n.Span }
func (n *TSNamespaceDecl) stmtNode()     {}

// ---------- Expressions ----------

// IdentExpr represents an identifier reference in expression position.
type IdentExpr struct {
	Name     string
	SymbolID SymbolID
	Span     Span
}

func (n *IdentExpr) GetSpan() Span { return n.Span }
func (n *IdentExpr) exprNode()     {}

// PrivateIdentExpr represents #name in expression position.
type PrivateIdentExpr struct {
	Name string
	Span Span
}

func (n *PrivateIdentExpr) GetSpan() Span { return n.Span }
func (n *PrivateIdentExpr) exprNode()     {}

// NullLit represents null.
type NullLit struct {
	Span Span
}

func (n *NullLit) GetSpan() Span { return n.Span }
func (n *NullLit) exprNode()     {}

// BoolLit represents true or false.
type BoolLit struct {
	Value bool
	Span  Span
}

func (n *BoolLit) GetSpan() Span { return n.Span }
func (n *BoolLit) exprNode()     {}

// NumLit represents a numeric literal.
type NumLit struct {
	Value float64
	Raw   string
	Span  Span
}

func (n *NumLit) GetSpan() Span { return n.Span }
func (n *NumLit) exprNode()     {}

// BigIntLit represents a BigInt literal (e.g. 42n).
type BigIntLit struct {
	Value *big.Int
	Raw   string
	Span  Span
}

func (n *BigIntLit) GetSpan() Span { return n.Span }
func (n *BigIntLit) exprNode()     {}

// StrLit represents a string literal.
type StrLit struct {
	Value string
	Raw   string
	Span  Span
}

func (n *StrLit) GetSpan() Span { return n.Span }
func (n *StrLit) exprNode()     {}

// RegExpLit represents a regular expression literal /pattern/flags.
type RegExpLit struct {
	Pattern string
	Flags   string
	Span    Span
}

func (n *RegExpLit) GetSpan() Span { return n.Span }
func (n *RegExpLit) exprNode()     {}

// TemplateElem is one static text segment in a template literal.
type TemplateElem struct {
	Cooked    string
	HasCooked bool // false if invalid escape in tagged template
	Raw       string
	Tail      bool
	Span      Span
}

// TemplateLit represents a template literal.
type TemplateLit struct {
	Quasis []TemplateElem
	Exprs  []Expr
	Span   Span
}

func (n *TemplateLit) GetSpan() Span { return n.Span }
func (n *TemplateLit) exprNode()     {}

// TaggedTemplateExpr represents a tagged template literal.
type TaggedTemplateExpr struct {
	Tag   Expr
	Quasi *TemplateLit
	Span  Span
}

func (n *TaggedTemplateExpr) GetSpan() Span { return n.Span }
func (n *TaggedTemplateExpr) exprNode()     {}

// ThisExpr represents this.
type ThisExpr struct {
	Span Span
}

func (n *ThisExpr) GetSpan() Span { return n.Span }
func (n *ThisExpr) exprNode()     {}

// SuperExpr represents super.
type SuperExpr struct {
	Span Span
}

func (n *SuperExpr) GetSpan() Span { return n.Span }
func (n *SuperExpr) exprNode()     {}

// SpreadExpr represents ...arg in array literals, call arguments, or object literals.
type SpreadExpr struct {
	Arg  Expr
	Span Span
}

func (n *SpreadExpr) GetSpan() Span { return n.Span }
func (n *SpreadExpr) exprNode()     {}

// ArrayExpr represents an array literal (nil element represents an elision/hole).
type ArrayExpr struct {
	Elems []Expr
	Span  Span
}

func (n *ArrayExpr) GetSpan() Span { return n.Span }
func (n *ArrayExpr) exprNode()     {}

// PropKind classifies an object literal property.
type PropKind uint8

const (
	PropInit PropKind = iota
	PropGet
	PropSet
	PropMethod
	PropSpread
)

// ObjectProp represents one entry in an ObjectExpr.
type ObjectProp struct {
	Kind      PropKind
	Key       Expr // nil for PropSpread
	Value     Expr
	Computed  bool
	Shorthand bool
	Span      Span
}

// ObjectExpr represents an object literal.
type ObjectExpr struct {
	Props []ObjectProp
	Span  Span
}

func (n *ObjectExpr) GetSpan() Span { return n.Span }
func (n *ObjectExpr) exprNode()     {}

// FuncExpr represents a function expression.
type FuncExpr struct {
	Func *FuncNode
}

func (n *FuncExpr) GetSpan() Span { return n.Func.Span }
func (n *FuncExpr) exprNode()     {}

// ArrowFuncExpr represents an arrow function expression.
type ArrowFuncExpr struct {
	Params     []Param
	BodyBlock  *BlockStmt // mutually exclusive with BodyExpr
	BodyExpr   Expr
	Async      bool
	Expression bool
	ScopeID    ScopeID
	Span       Span
}

func (n *ArrowFuncExpr) GetSpan() Span { return n.Span }
func (n *ArrowFuncExpr) exprNode()     {}

// ClassExpr represents a class expression.
type ClassExpr struct {
	Class *ClassNode
}

func (n *ClassExpr) GetSpan() Span { return n.Class.Span }
func (n *ClassExpr) exprNode()     {}

// UnaryExpr represents a prefix unary operator.
type UnaryExpr struct {
	Op   TokenKind
	Arg  Expr
	Span Span
}

func (n *UnaryExpr) GetSpan() Span { return n.Span }
func (n *UnaryExpr) exprNode()     {}

// UpdateExpr represents prefix or postfix ++ / --.
type UpdateExpr struct {
	Op     TokenKind
	Arg    Expr
	Prefix bool
	Span   Span
}

func (n *UpdateExpr) GetSpan() Span { return n.Span }
func (n *UpdateExpr) exprNode()     {}

// BinaryExpr represents a binary operator expression.
type BinaryExpr struct {
	Op    TokenKind
	Left  Expr
	Right Expr
	Span  Span
}

func (n *BinaryExpr) GetSpan() Span { return n.Span }
func (n *BinaryExpr) exprNode()     {}

// LogicalExpr represents a short-circuiting logical expression (&&, ||, ??).
type LogicalExpr struct {
	Op    TokenKind
	Left  Expr
	Right Expr
	Span  Span
}

func (n *LogicalExpr) GetSpan() Span { return n.Span }
func (n *LogicalExpr) exprNode()     {}

// CondExpr represents a ternary conditional expression.
type CondExpr struct {
	Test       Expr
	Consequent Expr
	Alternate  Expr
	Span       Span
}

func (n *CondExpr) GetSpan() Span { return n.Span }
func (n *CondExpr) exprNode()     {}

// AssignExpr represents an assignment expression.
type AssignExpr struct {
	Op      TokenKind
	LeftPat Pat  // non-nil for destructuring assignment targets
	Left    Expr // non-nil for identifier/member targets
	Right   Expr
	Span    Span
}

func (n *AssignExpr) GetSpan() Span { return n.Span }
func (n *AssignExpr) exprNode()     {}

// SeqExpr represents a comma-separated sequence expression.
type SeqExpr struct {
	Exprs []Expr
	Span  Span
}

func (n *SeqExpr) GetSpan() Span { return n.Span }
func (n *SeqExpr) exprNode()     {}

// MemberExpr represents object.prop (Computed=false) or object[prop] (Computed=true).
type MemberExpr struct {
	Object   Expr
	Prop     Expr
	PropName string
	Computed bool
	Optional bool
	Private  bool
	Span     Span
}

func (n *MemberExpr) GetSpan() Span { return n.Span }
func (n *MemberExpr) exprNode()     {}

// CallExpr represents a call expression.
type CallExpr struct {
	Callee   Expr
	Args     []Expr
	Optional bool
	Span     Span
}

func (n *CallExpr) GetSpan() Span { return n.Span }
func (n *CallExpr) exprNode()     {}

// NewExpr represents a new expression.
type NewExpr struct {
	Callee Expr
	Args   []Expr
	Span   Span
}

func (n *NewExpr) GetSpan() Span { return n.Span }
func (n *NewExpr) exprNode()     {}

// ChainExpr wraps an optional chaining expression.
type ChainExpr struct {
	Expr Expr
	Span Span
}

func (n *ChainExpr) GetSpan() Span { return n.Span }
func (n *ChainExpr) exprNode()     {}

// MetaPropExpr represents new.target or import.meta.
type MetaPropExpr struct {
	Meta string
	Prop string
	Span Span
}

func (n *MetaPropExpr) GetSpan() Span { return n.Span }
func (n *MetaPropExpr) exprNode()     {}

// YieldExpr represents yield or yield*.
type YieldExpr struct {
	Arg      Expr
	Delegate bool
	Span     Span
}

func (n *YieldExpr) GetSpan() Span { return n.Span }
func (n *YieldExpr) exprNode()     {}

// AwaitExpr represents await arg.
type AwaitExpr struct {
	Arg  Expr
	Span Span
}

func (n *AwaitExpr) GetSpan() Span { return n.Span }
func (n *AwaitExpr) exprNode()     {}

// ParenExpr represents a parenthesized expression.
type ParenExpr struct {
	Expr Expr
	Span Span
}

func (n *ParenExpr) GetSpan() Span { return n.Span }
func (n *ParenExpr) exprNode()     {}

// TSAsExpr represents "expr as Type".
type TSAsExpr struct {
	Expr Expr
	Span Span
}

func (n *TSAsExpr) GetSpan() Span { return n.Span }
func (n *TSAsExpr) exprNode()     {}

// TSSatisfiesExpr represents "expr satisfies Type".
type TSSatisfiesExpr struct {
	Expr Expr
	Span Span
}

func (n *TSSatisfiesExpr) GetSpan() Span { return n.Span }
func (n *TSSatisfiesExpr) exprNode()     {}

// TSNonNullExpr represents "expr!".
type TSNonNullExpr struct {
	Expr Expr
	Span Span
}

func (n *TSNonNullExpr) GetSpan() Span { return n.Span }
func (n *TSNonNullExpr) exprNode()     {}

// TSInstantiationExpr represents "expr<TypeArgs>".
type TSInstantiationExpr struct {
	Expr Expr
	Span Span
}

func (n *TSInstantiationExpr) GetSpan() Span { return n.Span }
func (n *TSInstantiationExpr) exprNode()     {}

// ---------- Patterns ----------

// IdentPat represents a bound identifier in a declaration or destructuring pattern.
type IdentPat struct {
	Name     string
	SymbolID SymbolID
	Span     Span
}

func (n *IdentPat) GetSpan() Span { return n.Span }
func (n *IdentPat) patNode()      {}

// ArrayPat represents an array destructuring pattern (nil element is a hole).
type ArrayPat struct {
	Elems []Pat
	Rest  *RestPat
	Span  Span
}

func (n *ArrayPat) GetSpan() Span { return n.Span }
func (n *ArrayPat) patNode()      {}

// ObjectPatProp is one property entry inside an ObjectPat.
type ObjectPatProp struct {
	Key       Expr
	Value     Pat
	Computed  bool
	Shorthand bool
	Span      Span
}

// ObjectPat represents an object destructuring pattern.
type ObjectPat struct {
	Props []ObjectPatProp
	Rest  *RestPat
	Span  Span
}

func (n *ObjectPat) GetSpan() Span { return n.Span }
func (n *ObjectPat) patNode()      {}

// AssignPat represents "left = right" (default value in a destructuring pattern or parameter).
type AssignPat struct {
	Left  Pat
	Right Expr
	Span  Span
}

func (n *AssignPat) GetSpan() Span { return n.Span }
func (n *AssignPat) patNode()      {}

// RestPat represents "...arg" in an array/object pattern or parameter list.
type RestPat struct {
	Arg  Pat
	Span Span
}

func (n *RestPat) GetSpan() Span { return n.Span }
func (n *RestPat) patNode()      {}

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

// ClassNode holds the shared fields of ClassDecl and ClassExpr.
type ClassNode struct {
	ID              *IdentPat
	Super           Expr
	Body            []ClassElem
	Abstract        bool
	Declare         bool
	Decorated       bool
	ParamProperties bool // TypeScript constructor parameter properties
	ScopeID         ScopeID
	Span            Span
}

func (n *ClassNode) GetSpan() Span { return n.Span }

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
