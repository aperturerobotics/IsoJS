package compiler

import "context"

// TopLevelNames parses source as a script and returns the names it binds in
// its top-level scope, in source order without repeats: the lexical and
// function declarations of its top-level statements and every var declared
// anywhere outside a nested function, since var hoists out of blocks, loops
// and try bodies. A REPL returns these names so later turns can see them. It
// returns nil when source does not parse; the parse runs only the grammar,
// without the early errors or scope analysis Compile applies.
func TopLevelNames(source string) []string {
	names, _ := TopLevelNamesContext(context.Background(), source)
	return names
}

// TopLevelNamesContext is TopLevelNames under ctx. Once ctx ends, the parse
// stops and the error is ctx's own, which is the only error it returns.
func TopLevelNamesContext(ctx context.Context, source string) ([]string, error) {
	// Parse the program and give up on a syntax error.
	ast, err := parseScript(ctx, source)
	if ast == nil {
		return nil, err
	}

	// Collect each top-level statement's bindings in source order.
	c := topNameCollector{seen: make(map[string]bool)}
	for _, st := range ast.Body {
		switch s := st.(type) {
		case *VarDecl:
			c.addDecl(s)
		case *FuncDecl:
			if !s.Declare {
				c.add(s.Name)
			}
		case *ClassDecl:
			if !s.Declare {
				c.add(s.Name)
			}
		default:
			c.hoistVars(st)
		}
	}
	return c.names, nil
}

// topNameCollector accumulates unique binding names in first-seen order.
type topNameCollector struct {
	names []string
	seen  map[string]bool
}

// add records name once, ignoring an empty name.
func (c *topNameCollector) add(name string) {
	if name != "" && !c.seen[name] {
		c.seen[name] = true
		c.names = append(c.names, name)
	}
}

// addDecl records every identifier a non-ambient declaration binds.
func (c *topNameCollector) addDecl(d *VarDecl) {
	if d == nil || d.Declare {
		return
	}
	for _, dc := range d.Decls {
		for _, id := range patternBindings(dc.ID, nil) {
			c.add(id.Name)
		}
	}
}

// hoistVars records the var declarations nested in st, descending through
// the statements that share the enclosing var scope and stopping at
// function bodies, which own their own.
func (c *topNameCollector) hoistVars(st Stmt) {
	switch s := st.(type) {
	case *VarDecl:
		if s.Kind == VarKindVar {
			c.addDecl(s)
		}
	case *BlockStmt:
		c.hoistList(s.Body)
	case *IfStmt:
		c.hoistVars(s.Cons)
		c.hoistVars(s.Alt)
	case *ForStmt:
		if s.InitDecl != nil {
			c.hoistVars(s.InitDecl)
		}
		c.hoistVars(s.Body)
	case *ForInOfStmt:
		if s.LeftDecl != nil {
			c.hoistVars(s.LeftDecl)
		}
		c.hoistVars(s.Body)
	case *WhileStmt:
		c.hoistVars(s.Body)
	case *DoWhileStmt:
		c.hoistVars(s.Body)
	case *TryStmt:
		c.hoistBlock(s.Block)
		if s.Handler != nil {
			c.hoistBlock(s.Handler.Body)
		}
		c.hoistBlock(s.Final)
	case *SwitchStmt:
		for _, cs := range s.Cases {
			c.hoistList(cs.Cons)
		}
	case *LabeledStmt:
		c.hoistVars(s.Body)
	case *WithStmt:
		c.hoistVars(s.Body)
	}
}

// hoistBlock records the var declarations in a possibly absent block.
func (c *topNameCollector) hoistBlock(b *BlockStmt) {
	if b != nil {
		c.hoistList(b.Body)
	}
}

// hoistList records the var declarations in each statement of list.
func (c *topNameCollector) hoistList(list []Stmt) {
	for _, st := range list {
		c.hoistVars(st)
	}
}
