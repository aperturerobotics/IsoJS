package syntax

// Scoping holds the complete scope tree and resolved symbols for a Program.
type Scoping struct {
	// Scopes lists every scope indexed by ScopeID.
	Scopes []Scope
	// Symbols lists every symbol indexed by SymbolID.
	Symbols []Symbol
	// ArgsOwner marks function scopes whose arguments object is read.
	ArgsOwner map[ScopeID]bool
}

func (sc *Scoping) pushScope(parent ScopeID, kind ScopeKind) ScopeID {
	id := ScopeID(len(sc.Scopes))
	isFunc := kind == ScopeRoot || kind == ScopeFunction || kind == ScopeArrow || kind == ScopeStaticBlock
	sc.Scopes = append(sc.Scopes, Scope{
		ID:             id,
		Parent:         parent,
		Kind:           kind,
		Bindings:       make(map[string]SymbolID),
		IsFuncBoundary: isFunc,
	})
	return id
}

func (sc *Scoping) declare(scopeID ScopeID, name string, flags SymbolFlags, span Span) SymbolID {
	// Reuse an existing var/func binding in the same scope when appropriate.
	scope := &sc.Scopes[scopeID]
	if existing, ok := scope.Bindings[name]; ok {
		if flags&(SymVar|SymFunc|SymParam) != 0 && sc.Symbols[existing].Flags&(SymVar|SymFunc|SymParam) != 0 {
			return existing
		}
	}
	id := SymbolID(len(sc.Symbols))
	sc.Symbols = append(sc.Symbols, Symbol{
		ID:      id,
		Name:    name,
		ScopeID: scopeID,
		Flags:   flags,
		Span:    span,
	})
	scope.Bindings[name] = id
	return id
}

// Lookup resolves name starting from scopeID, returning the SymbolID or NoSymbol.
func (sc *Scoping) Lookup(scopeID ScopeID, name string) SymbolID {
	for cur := scopeID; cur != NoScope; cur = sc.Scopes[cur].Parent {
		if sym, ok := sc.Scopes[cur].Bindings[name]; ok {
			return sym
		}
	}
	return NoSymbol
}

// EnclosingFunc returns the nearest function/root/arrow/static-block scope containing scopeID.
func (sc *Scoping) EnclosingFunc(scopeID ScopeID) ScopeID {
	for cur := scopeID; cur != NoScope; cur = sc.Scopes[cur].Parent {
		if sc.Scopes[cur].IsFuncBoundary {
			return cur
		}
	}
	return 0
}
