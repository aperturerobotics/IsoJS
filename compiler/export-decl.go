package compiler

// ExportDeclKind classifies an ES module export declaration.
type ExportDeclKind uint8

const (
	// ExportDeclNamed exports a local declaration, a local export list,
	// or a re-export list from another module.
	ExportDeclNamed ExportDeclKind = iota
	// ExportDeclDefault exports a default value, function, or class.
	ExportDeclDefault
	// ExportDeclAll re-exports all bindings (or a namespace) from another module.
	ExportDeclAll
)

// ExportSpec is one entry in a braced export list (`local as exported`).
type ExportSpec struct {
	// Sp is the source span of the specifier.
	Sp Span
	// Local is the local binding name (or imported name when Source != "").
	Local string
	// Exported is the exported name.
	Exported string
	// LocalIdent is the identifier expression referencing Local when Source == "".
	LocalIdent *IdentExpr
}

// ExportDecl is the AST node for a top-level ES module export declaration.
type ExportDecl struct {
	// Sp is the source span of the node.
	Sp Span
	// Kind classifies this export declaration.
	Kind ExportDeclKind
	// Decl holds the exported declaration for `export var/let/const/function/class`
	// or named `export default function name() {}` / `export default class Name {}`.
	Decl Stmt
	// Expr holds the exported expression for `export default <expr>`.
	Expr Expr
	// Specs holds the entries for `export { ... }` or `export { ... } from "..."`.
	Specs []ExportSpec
	// Source is the module specifier for `from "..."` re-exports, or empty.
	Source string
	// StarAs is the namespace name for `export * as ns from "..."`, or empty.
	StarAs string
}

// Span returns the source span of the export declaration.
func (s *ExportDecl) Span() Span { return s.Sp }

func (s *ExportDecl) stmtNode() {}
