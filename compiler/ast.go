package compiler

import "math/big"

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

// ProgramAST is the root AST node for a parsed JavaScript or TypeScript source.
type ProgramAST struct {
	Sp   Span
	Body []Stmt
}

// Span returns the source span of the program.
func (p *ProgramAST) Span() Span { return p.Sp }

// --- Statements ---

type BlockStmt struct {
	Sp   Span
	Body []Stmt
}

func (s *BlockStmt) Span() Span { return s.Sp }
func (s *BlockStmt) stmtNode()  {}

type EmptyStmt struct {
	Sp Span
}

func (s *EmptyStmt) Span() Span { return s.Sp }
func (s *EmptyStmt) stmtNode()  {}

type ExprStmt struct {
	Sp   Span
	Expr Expr
}

func (s *ExprStmt) Span() Span { return s.Sp }
func (s *ExprStmt) stmtNode()  {}

type VarKind uint8

const (
	VarKindVar VarKind = iota
	VarKindLet
	VarKindConst
)

type VarDeclarator struct {
	Sp   Span
	ID   Pattern
	Init Expr
}

type VarDecl struct {
	Sp      Span
	Kind    VarKind
	Declare bool
	Decls   []VarDeclarator
}

func (s *VarDecl) Span() Span { return s.Sp }
func (s *VarDecl) stmtNode()  {}

type IfStmt struct {
	Sp   Span
	Test Expr
	Cons Stmt
	Alt  Stmt
}

func (s *IfStmt) Span() Span { return s.Sp }
func (s *IfStmt) stmtNode()  {}

type WhileStmt struct {
	Sp   Span
	Test Expr
	Body Stmt
}

func (s *WhileStmt) Span() Span { return s.Sp }
func (s *WhileStmt) stmtNode()  {}

type DoWhileStmt struct {
	Sp   Span
	Body Stmt
	Test Expr
}

func (s *DoWhileStmt) Span() Span { return s.Sp }
func (s *DoWhileStmt) stmtNode()  {}

type ForStmt struct {
	Sp       Span
	InitDecl *VarDecl
	InitExpr Expr
	Test     Expr
	Update   Expr
	Body     Stmt
}

func (s *ForStmt) Span() Span { return s.Sp }
func (s *ForStmt) stmtNode()  {}

type ForInOfStmt struct {
	Sp       Span
	IsOf     bool
	IsAwait  bool
	LeftDecl *VarDecl
	LeftExpr Expr
	Right    Expr
	Body     Stmt
}

func (s *ForInOfStmt) Span() Span { return s.Sp }
func (s *ForInOfStmt) stmtNode()  {}

type ReturnStmt struct {
	Sp  Span
	Arg Expr
}

func (s *ReturnStmt) Span() Span { return s.Sp }
func (s *ReturnStmt) stmtNode()  {}

type ThrowStmt struct {
	Sp  Span
	Arg Expr
}

func (s *ThrowStmt) Span() Span { return s.Sp }
func (s *ThrowStmt) stmtNode()  {}

type BreakStmt struct {
	Sp    Span
	Label string
}

func (s *BreakStmt) Span() Span { return s.Sp }
func (s *BreakStmt) stmtNode()  {}

type ContinueStmt struct {
	Sp    Span
	Label string
}

func (s *ContinueStmt) Span() Span { return s.Sp }
func (s *ContinueStmt) stmtNode()  {}

type LabeledStmt struct {
	Sp    Span
	Label string
	Body  Stmt
}

func (s *LabeledStmt) Span() Span { return s.Sp }
func (s *LabeledStmt) stmtNode()  {}

type SwitchCase struct {
	Sp   Span
	Test Expr // nil for default
	Cons []Stmt
}

type SwitchStmt struct {
	Sp    Span
	Disc  Expr
	Cases []SwitchCase
}

func (s *SwitchStmt) Span() Span { return s.Sp }
func (s *SwitchStmt) stmtNode()  {}

type CatchClause struct {
	Sp    Span
	Param Pattern // nil for optional catch binding
	Body  *BlockStmt
}

func (c *CatchClause) Span() Span { return c.Sp }

type TryStmt struct {
	Sp      Span
	Block   *BlockStmt
	Handler *CatchClause
	Final   *BlockStmt
}

func (s *TryStmt) Span() Span { return s.Sp }
func (s *TryStmt) stmtNode()  {}

type DebuggerStmt struct {
	Sp Span
}

func (s *DebuggerStmt) Span() Span { return s.Sp }
func (s *DebuggerStmt) stmtNode()  {}

type FuncParam struct {
	Sp      Span
	Pattern Pattern
	Default Expr
	Rest    bool
}

type FuncDecl struct {
	Sp        Span
	Name      string
	NameSpan  Span
	Params    []FuncParam
	Body      *BlockStmt
	Async     bool
	Generator bool
	Declare   bool
}

func (s *FuncDecl) Span() Span { return s.Sp }
func (s *FuncDecl) stmtNode()  {}

type ClassMemberKind uint8

const (
	ClassMethod ClassMemberKind = iota
	ClassGetter
	ClassSetter
	ClassField
	ClassStaticBlock
)

type ClassMember struct {
	Sp         Span
	Kind       ClassMemberKind
	Static     bool
	Computed   bool
	Private    bool
	Key        Expr
	KeyName    string
	Value      Expr
	Method     *FuncExpr
	StaticBody *BlockStmt
	Declare    bool
	Abstract   bool
}

type ClassDecl struct {
	Sp       Span
	Name     string
	NameSpan Span
	Super    Expr
	Members  []ClassMember
	Declare  bool
	Abstract bool
}

func (s *ClassDecl) Span() Span { return s.Sp }
func (s *ClassDecl) stmtNode()  {}

// --- Patterns ---

type IdentPattern struct {
	Sp   Span
	Name string
}

func (p *IdentPattern) Span() Span   { return p.Sp }
func (p *IdentPattern) patternNode() {}

type ArrayPatternElem struct {
	Sp      Span
	Pattern Pattern // nil for hole
	Default Expr
	Rest    bool
}

type ArrayPattern struct {
	Sp    Span
	Elems []ArrayPatternElem
}

func (p *ArrayPattern) Span() Span   { return p.Sp }
func (p *ArrayPattern) patternNode() {}

type ObjectPatternProp struct {
	Sp       Span
	Computed bool
	Key      Expr
	KeyName  string
	Value    Pattern
	Default  Expr
	Rest     bool
}

type ObjectPattern struct {
	Sp    Span
	Props []ObjectPatternProp
}

func (p *ObjectPattern) Span() Span   { return p.Sp }
func (p *ObjectPattern) patternNode() {}

// --- Expressions ---

type IdentExpr struct {
	Sp   Span
	Name string
}

func (e *IdentExpr) Span() Span { return e.Sp }
func (e *IdentExpr) exprNode()  {}

type ThisExpr struct {
	Sp Span
}

func (e *ThisExpr) Span() Span { return e.Sp }
func (e *ThisExpr) exprNode()  {}

type SuperExpr struct {
	Sp Span
}

func (e *SuperExpr) Span() Span { return e.Sp }
func (e *SuperExpr) exprNode()  {}

type NullLit struct {
	Sp Span
}

func (e *NullLit) Span() Span { return e.Sp }
func (e *NullLit) exprNode()  {}

type BoolLit struct {
	Sp  Span
	Val bool
}

func (e *BoolLit) Span() Span { return e.Sp }
func (e *BoolLit) exprNode()  {}

type NumLit struct {
	Sp  Span
	Val float64
	Raw string
}

func (e *NumLit) Span() Span { return e.Sp }
func (e *NumLit) exprNode()  {}

type BigIntLit struct {
	Sp  Span
	Val *big.Int
	Raw string
}

func (e *BigIntLit) Span() Span { return e.Sp }
func (e *BigIntLit) exprNode()  {}

type StrLit struct {
	Sp  Span
	Val string
}

func (e *StrLit) Span() Span { return e.Sp }
func (e *StrLit) exprNode()  {}

type RegExpLit struct {
	Sp      Span
	Pattern string
	Flags   string
}

func (e *RegExpLit) Span() Span { return e.Sp }
func (e *RegExpLit) exprNode()  {}

type TemplateExpr struct {
	Sp          Span
	Quasis      []string
	QuasisValid []bool
	RawQuasis   []string
	Exprs       []Expr
}

func (e *TemplateExpr) Span() Span { return e.Sp }
func (e *TemplateExpr) exprNode()  {}

type TaggedTemplateExpr struct {
	Sp    Span
	Tag   Expr
	Quasi *TemplateExpr
}

func (e *TaggedTemplateExpr) Span() Span { return e.Sp }
func (e *TaggedTemplateExpr) exprNode()  {}

type ParenExpr struct {
	Sp   Span
	Expr Expr
}

func (e *ParenExpr) Span() Span { return e.Sp }
func (e *ParenExpr) exprNode()  {}

type ArrayExpr struct {
	Sp    Span
	Elems []Expr // nil for hole
}

func (e *ArrayExpr) Span() Span { return e.Sp }
func (e *ArrayExpr) exprNode()  {}

type SpreadExpr struct {
	Sp  Span
	Arg Expr
}

func (e *SpreadExpr) Span() Span { return e.Sp }
func (e *SpreadExpr) exprNode()  {}

type ObjPropKind uint8

const (
	ObjPropInit ObjPropKind = iota
	ObjPropMethod
	ObjPropGet
	ObjPropSet
	ObjPropSpread
)

type ObjProp struct {
	Sp        Span
	Kind      ObjPropKind
	Computed  bool
	Shorthand bool
	Key       Expr
	KeyName   string
	Value     Expr
}

type ObjectExpr struct {
	Sp    Span
	Props []ObjProp
}

func (e *ObjectExpr) Span() Span { return e.Sp }
func (e *ObjectExpr) exprNode()  {}

type FuncExpr struct {
	Sp        Span
	Name      string
	Params    []FuncParam
	Body      *BlockStmt
	Async     bool
	Generator bool
}

func (e *FuncExpr) Span() Span { return e.Sp }
func (e *FuncExpr) exprNode()  {}

type ArrowExpr struct {
	Sp       Span
	Params   []FuncParam
	BodyStmt *BlockStmt
	BodyExpr Expr
	Async    bool
}

func (e *ArrowExpr) Span() Span { return e.Sp }
func (e *ArrowExpr) exprNode()  {}

type ClassExpr struct {
	Sp      Span
	Name    string
	Super   Expr
	Members []ClassMember
}

func (e *ClassExpr) Span() Span { return e.Sp }
func (e *ClassExpr) exprNode()  {}

type UnaryExpr struct {
	Sp  Span
	Op  string
	Arg Expr
}

func (e *UnaryExpr) Span() Span { return e.Sp }
func (e *UnaryExpr) exprNode()  {}

type UpdateExpr struct {
	Sp     Span
	Op     string // "++" or "--"
	Prefix bool
	Arg    Expr
}

func (e *UpdateExpr) Span() Span { return e.Sp }
func (e *UpdateExpr) exprNode()  {}

type BinaryExpr struct {
	Sp    Span
	Op    string
	Left  Expr
	Right Expr
}

func (e *BinaryExpr) Span() Span { return e.Sp }
func (e *BinaryExpr) exprNode()  {}

type LogicalExpr struct {
	Sp    Span
	Op    string // "&&", "||", "??"
	Left  Expr
	Right Expr
}

func (e *LogicalExpr) Span() Span { return e.Sp }
func (e *LogicalExpr) exprNode()  {}

type CondExpr struct {
	Sp   Span
	Test Expr
	Cons Expr
	Alt  Expr
}

func (e *CondExpr) Span() Span { return e.Sp }
func (e *CondExpr) exprNode()  {}

type AssignExpr struct {
	Sp    Span
	Op    string // "=", "+=", "-=", etc.
	Left  Expr
	Right Expr
}

func (e *AssignExpr) Span() Span { return e.Sp }
func (e *AssignExpr) exprNode()  {}

type SeqExpr struct {
	Sp    Span
	Exprs []Expr
}

func (e *SeqExpr) Span() Span { return e.Sp }
func (e *SeqExpr) exprNode()  {}

type MemberExpr struct {
	Sp       Span
	Object   Expr
	Property Expr
	Computed bool
	Optional bool
}

func (e *MemberExpr) Span() Span { return e.Sp }
func (e *MemberExpr) exprNode()  {}

type CallExpr struct {
	Sp       Span
	Callee   Expr
	Args     []Expr
	Optional bool
}

func (e *CallExpr) Span() Span { return e.Sp }
func (e *CallExpr) exprNode()  {}

type NewExpr struct {
	Sp     Span
	Callee Expr
	Args   []Expr
}

func (e *NewExpr) Span() Span { return e.Sp }
func (e *NewExpr) exprNode()  {}

type AwaitExpr struct {
	Sp  Span
	Arg Expr
}

func (e *AwaitExpr) Span() Span { return e.Sp }
func (e *AwaitExpr) exprNode()  {}

type YieldExpr struct {
	Sp       Span
	Arg      Expr
	Delegate bool
}

func (e *YieldExpr) Span() Span { return e.Sp }
func (e *YieldExpr) exprNode()  {}

type MetaPropExpr struct {
	Sp   Span
	Meta string // "new"
	Prop string // "target"
}

func (e *MetaPropExpr) Span() Span { return e.Sp }
func (e *MetaPropExpr) exprNode()  {}

type ChainExpr struct {
	Sp   Span
	Expr Expr
}

func (e *ChainExpr) Span() Span { return e.Sp }
func (e *ChainExpr) exprNode()  {}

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
