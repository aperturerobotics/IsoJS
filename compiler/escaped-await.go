package compiler

// escapedKeywordMessage refuses a keyword spelled with an escape.
const escapedKeywordMessage = "Keywords cannot contain escape characters"

// escAwaitState models how psychoscript reads an escaped await at the top
// level of an async program. Its module parse reads every such await in an
// operand position as the operator and reports the escape. When that parse
// fails it renames the escaped awaits before the failure to a plain name and
// parses again; when it succeeds with an escaped await read as the operator,
// the program fails with the module parse's first error. IsoJS parses each
// one as a name, then, when one could start an await expression, parses
// again in operator mode to find which psychoscript keeps as operators.
type escAwaitState struct {
	// refAt is one past the offset of the first escaped await read in an
	// operand position, or 0: an error of the module parse.
	refAt uint32
	// seen marks an escaped await followed by a token that may begin an
	// operand, which may be the operator in the module parse.
	seen bool
	// ops selects operator mode, where each escaped await in an operand
	// position at or after floor is the operator.
	ops   bool
	floor uint32
	// opAt is one past the offset of the first await operator mode read as
	// the operator, or 0.
	opAt uint32
}

// escapedAwaitOp notes the escaped await at the current top-level operand
// position starting at at, and reports whether to read it as the operator.
func (p *parser) escapedAwaitOp(at uint32) bool {
	// Note the module error and whether an operand may follow.
	e := &p.escAwait
	if e.refAt == 0 {
		e.refAt = at + 1
	}
	if !e.ops {
		e.seen = e.seen || p.looksLikeAwaitExpr()
		return false
	}

	// Operator mode reads each await past the renamed ones as the operator.
	if at < e.floor {
		return false
	}
	if e.opAt == 0 {
		e.opAt = at + 1
	}
	return true
}

// escapedAwaitOps returns psychoscript's error for a program that parsed
// with its escaped top-level awaits as names, or nil when psychoscript
// reads each of them as a name too. Each pass parses src again in operator
// mode; a failure renames every escaped await before it, as psychoscript's
// passes do one at a time, and a failure with none to rename is the
// program's error. It parses at most once per escaped await.
func (p *parser) escapedAwaitOps(src string, typescript bool) *CompileError {
	floor := uint32(0)
	for {
		// Parse with the awaits before floor renamed.
		q := newParser(src, typescript, false)
		q.escAwait.ops, q.escAwait.floor = true, floor
		_, err := q.parseProgram()
		op := q.escAwait.opAt
		if err == nil && op == 0 {
			return nil
		}
		if q.lex.recovered != nil {
			return q.lex.recovered
		}
		if err == nil || op == 0 || err.Offset == nil || *err.Offset < op-1 {
			return p.awaitBindingFirst(parseErrorAt(escapedKeywordMessage, ^uint32(0)-1))
		}

		// Rename up to the failure, which is past the first operator.
		floor = *err.Offset + 1
	}
}
