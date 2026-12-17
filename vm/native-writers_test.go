package vm

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestNativeWritesGoThroughOwnNative fails when module source writes into a
// NativeData it got from Obj.Native or a *NativeData type assertion or type
// switch, or stores such a payload where this check can't follow it. A clone
// shares its template's payloads (Heap.sharedNatives), so such a write would
// reach every other session; writers take the payload from Heap.OwnNative
// instead.
//
// The check is syntactic and over approximates: it follows names bound by :=,
// = and var, copies of those names, type switch cases, field and index chains
// and pointer stores, a payload passed to a module function (into the
// *NativeData parameter of every function or method of that name), and a
// function declared to return a *NativeData that returns one (as a new
// source at its callers). It reports a payload stored
// into a field, element, composite literal, channel or append, since a later
// read of that store is not followed. What it can't see is a payload reached
// through reflection or an interface method of another name.
func TestNativeWritesGoThroughOwnNative(t *testing.T) {
	// Parse every non-test file in the module and check them together.
	fset := token.NewFileSet()
	var files []*ast.File
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		files = append(files, f)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, pos := range nativeWrites(files) {
		t.Errorf("%s writes or stores a payload from Native(); take it from Heap.OwnNative", fset.Position(pos))
	}
}

// TestNativeWritesCatchesBypasses checks that nativeWrites reports a write or
// store inside every function named bad*, and nothing inside ok*.
func TestNativeWritesCatchesBypasses(t *testing.T) {
	// Each bad function writes or leaks a shared payload one way.
	src := `package p
func badField(o *Obj) { o.Native().Data = x }
func badBound(o *Obj) { nd := o.Native(); nd.Host = h }
func badVar(o *Obj) { var nd = o.Native(); nd.Name = "x" }
func badChain(o *Obj) { nd := o.Native(); nd.Data.Kind = k }
func badStar(o *Obj) { *o.Native() = NativeData{} }
func badCommaOk(o *Obj) { p, _ := o.Payload.(*NativeData); p.Length++ }
func badAssert(o *Obj) { o.Payload.(*vm.NativeData).Fn = nil }
func badSwitch(o *Obj) { switch p := o.Payload.(type) { case *NativeData: p.Data = x } }
func badAlias(o *Obj) { nd := o.Native(); y := nd; y.Data = x }
func badHelper(nd *NativeData) { nd.Data = x }
func callsHelper(o *Obj) { badHelper(o.Native()) }
func getNative(o *Obj) *NativeData { return o.Native() }
func badReturned(o *Obj) { getNative(o).Length = 2 }
func badStore(s *S, o *Obj) { s.nd = o.Native() }
func badRange(o *Obj) { for _, nd := range []*NativeData{o.Native()} { nd.Data = x } }
func badAppend(l []*NativeData, o *Obj) { l = append(l, o.Native()) }
func okOwn(h *Heap, id Id) { h.OwnNative(id).Data = x; nd := h.Get(id).Native(); _ = nd.Name; readOnly(nd) }
func readOnly(nd *NativeData) { _ = nd.Name }
func okLocal(o *Obj) { nd := o.Native(); nd = nil; _ = nd }
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := nativeWrites([]*ast.File{f})

	// Count the reports inside each function.
	for _, d := range f.Decls {
		fd := d.(*ast.FuncDecl)
		n := 0
		for _, pos := range got {
			if pos >= fd.Pos() && pos < fd.End() {
				n++
			}
		}
		name := fd.Name.Name
		switch {
		case strings.HasPrefix(name, "bad") && n == 0:
			t.Errorf("%s: no report", name)
		case strings.HasPrefix(name, "ok") && n != 0:
			t.Errorf("%s: %d reports, want none", name, n)
		}
	}
}

// nativeFlow is the over approximate set of places a shared payload may
// reach in a set of files.
type nativeFlow struct {
	// funcs lists the declared functions and methods by name.
	funcs map[string][]*ast.FuncDecl
	// bound holds each name that may hold a payload.
	bound map[*ast.Object]bool
	// returners holds the name of each function that may return a payload.
	returners map[string]bool
}

// nativeWrites returns the position of each assignment or increment in files
// whose target reaches into a payload from Native(), a *NativeData assertion
// or type switch, or a name the payload flows to, and of each store of such a
// payload into a field, element, composite literal, channel or append.
func nativeWrites(files []*ast.File) []token.Pos {
	// Index the declared functions by name.
	nf := &nativeFlow{
		funcs:     map[string][]*ast.FuncDecl{},
		bound:     map[*ast.Object]bool{},
		returners: map[string]bool{},
	}
	for _, f := range files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok {
				nf.funcs[fd.Name.Name] = append(nf.funcs[fd.Name.Name], fd)
			}
		}
	}

	// Propagate the payload through bindings, calls and returns until
	// nothing new is reached.
	for {
		n := len(nf.bound) + len(nf.returners)
		for _, f := range files {
			nf.propagate(f)
		}
		if len(nf.bound)+len(nf.returners) == n {
			break
		}
	}

	// Report writes into a payload and stores that leak one.
	var out []token.Pos
	for _, f := range files {
		out = nf.report(f, out)
	}
	return out
}

// propagate adds the names and functions f lets a payload reach.
func (nf *nativeFlow) propagate(f *ast.File) {
	// Walk each function so a return is charged to its declaration.
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				nf.bind(n.Lhs, n.Rhs)
			case *ast.ValueSpec:
				lhs := make([]ast.Expr, len(n.Names))
				for i, id := range n.Names {
					lhs[i] = id
				}
				nf.bind(lhs, n.Values)
			case *ast.RangeStmt:
				if nf.source(n.X) || nf.holdsSource(n.X) {
					nf.bind([]ast.Expr{n.Value}, []ast.Expr{n.X})
				}
			case *ast.TypeSwitchStmt:
				nf.bindSwitch(n)
			case *ast.CallExpr:
				nf.bindArgs(n)
			case *ast.ReturnStmt:
				// OwnNative returns a private payload, so it is no source.
				if fd.Name.Name == "OwnNative" {
					break
				}
				for i, r := range n.Results {
					if nf.source(r) && resultIsNative(fd, i) {
						nf.returners[fd.Name.Name] = true
					}
				}
			}
			return true
		})
	}
}

// bind marks each name on the left that receives a payload from the right,
// including every name of a multi value form with a single source.
func (nf *nativeFlow) bind(lhs, rhs []ast.Expr) {
	mark := func(e ast.Expr) {
		if id, ok := e.(*ast.Ident); ok && id.Obj != nil {
			nf.bound[id.Obj] = true
		}
	}
	if len(rhs) == 1 && len(lhs) > 1 {
		if nf.source(rhs[0]) {
			for _, l := range lhs {
				mark(l)
			}
		}
		return
	}
	for i, r := range rhs {
		if i < len(lhs) && (nf.source(r) || nf.holdsSource(r)) {
			mark(lhs[i])
		}
	}
}

// bindSwitch marks the switch's name in each case that matches *NativeData,
// whatever the switched value.
func (nf *nativeFlow) bindSwitch(s *ast.TypeSwitchStmt) {
	// Find the name the switch binds.
	as, ok := s.Assign.(*ast.AssignStmt)
	if !ok || len(as.Lhs) != 1 {
		return
	}
	name := as.Lhs[0].(*ast.Ident).Name

	// Mark each use of it in the matching cases.
	for _, c := range s.Body.List {
		cc := c.(*ast.CaseClause)
		match := false
		for _, t := range cc.List {
			match = match || isNativeType(t)
		}
		if !match {
			continue
		}
		for _, st := range cc.Body {
			ast.Inspect(st, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && id.Name == name && id.Obj != nil {
					nf.bound[id.Obj] = true
				}
				return true
			})
		}
	}
}

// bindArgs marks the parameters that receive a payload at a call, in every
// declared function or method with the callee's name.
func (nf *nativeFlow) bindArgs(c *ast.CallExpr) {
	name := calleeName(c)
	for i, a := range c.Args {
		if !nf.source(a) {
			continue
		}
		for _, fd := range nf.funcs[name] {
			if p := paramAt(fd, i); p != nil && p.Obj != nil {
				nf.bound[p.Obj] = true
			}
		}
	}
}

// report appends the position of each write into a payload in f, and of each
// store that leaks one.
func (nf *nativeFlow) report(f *ast.File, out []token.Pos) []token.Pos {
	// target reports a write whose target, stripped of fields, indexes and
	// dereferences, is a payload and is not the bare name itself.
	target := func(e ast.Expr) {
		root, reached := e, false
		for {
			switch x := root.(type) {
			case *ast.SelectorExpr:
				root, reached = x.X, true
				continue
			case *ast.IndexExpr:
				root, reached = x.X, true
				continue
			case *ast.StarExpr:
				root, reached = x.X, true
				continue
			case *ast.ParenExpr:
				root = x.X
				continue
			}
			break
		}
		if reached && nf.source(root) {
			out = append(out, e.Pos())
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				if n.Tok != token.DEFINE {
					target(l)
				}
				// A payload stored anywhere but a plain name leaks.
				if _, plain := l.(*ast.Ident); !plain && i < len(n.Rhs) && len(n.Rhs) == len(n.Lhs) && nf.source(n.Rhs[i]) {
					out = append(out, n.Rhs[i].Pos())
				}
			}
		case *ast.IncDecStmt:
			target(n.X)
		case *ast.CompositeLit:
			for _, e := range n.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					e = kv.Value
				}
				if nf.source(e) {
					out = append(out, e.Pos())
				}
			}
		case *ast.SendStmt:
			if nf.source(n.Value) {
				out = append(out, n.Value.Pos())
			}
		case *ast.CallExpr:
			if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "append" {
				for _, a := range n.Args[1:] {
					if nf.source(a) {
						out = append(out, a.Pos())
					}
				}
			}
		}
		return true
	})
	return out
}

// holdsSource reports whether e is a composite literal with a payload among
// its elements, which ranging over hands out.
func (nf *nativeFlow) holdsSource(e ast.Expr) bool {
	cl, ok := e.(*ast.CompositeLit)
	if !ok {
		return false
	}
	for _, x := range cl.Elts {
		if kv, ok := x.(*ast.KeyValueExpr); ok {
			x = kv.Value
		}
		if nf.source(x) {
			return true
		}
	}
	return false
}

// source reports whether e may yield a shared payload: a call of a method
// named Native with no arguments, a type assertion to *NativeData, a name the
// payload reached, or a call of a function that returns one.
func (nf *nativeFlow) source(e ast.Expr) bool {
	// Strip parentheses, then match each form.
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			break
		}
		e = p.X
	}
	switch x := e.(type) {
	case *ast.Ident:
		return x.Obj != nil && nf.bound[x.Obj]
	case *ast.CallExpr:
		name := calleeName(x)
		return (name == "Native" && len(x.Args) == 0) || nf.returners[name]
	case *ast.TypeAssertExpr:
		return x.Type != nil && isNativeType(x.Type)
	}
	return false
}

// isNativeType reports whether t spells *NativeData, qualified or not.
func isNativeType(t ast.Expr) bool {
	star, ok := t.(*ast.StarExpr)
	if !ok {
		return false
	}
	switch x := star.X.(type) {
	case *ast.Ident:
		return x.Name == "NativeData"
	case *ast.SelectorExpr:
		return x.Sel.Name == "NativeData"
	}
	return false
}

// calleeName returns the name a call invokes, a function or a method, or ""
// for a call of a computed value.
func calleeName(c *ast.CallExpr) string {
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

// paramAt returns the name of fd's parameter i when it is declared
// *NativeData, or nil. Matching the declared type keeps a call from binding
// the parameters of an unrelated function that shares the callee's name.
func paramAt(fd *ast.FuncDecl, i int) *ast.Ident {
	// Walk the parameter fields to the one holding index i.
	for _, fl := range fd.Type.Params.List {
		if i < len(fl.Names) {
			if isNativeType(fl.Type) {
				return fl.Names[i]
			}
			return nil
		}
		i -= len(fl.Names)
	}
	return nil
}

// resultIsNative reports whether fd's result i is declared *NativeData.
func resultIsNative(fd *ast.FuncDecl, i int) bool {
	// Walk the result fields, an unnamed one counting as one result.
	if fd.Type.Results == nil {
		return false
	}
	for _, fl := range fd.Type.Results.List {
		n := max(len(fl.Names), 1)
		if i < n {
			return isNativeType(fl.Type)
		}
		i -= n
	}
	return false
}
