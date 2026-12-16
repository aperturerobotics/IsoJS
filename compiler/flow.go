package compiler

import "strings"

// flow.go ports oxc's Flow check (oxc_parser lib.rs flow_error): when a
// JavaScript program fails to parse and the first comment the lexer
// scanned names @flow, oxc replaces every parse error with one that says
// Flow is not supported, at that comment.

// flowError returns err, or the Flow error in its place when the program
// is JavaScript and its first scanned comment contains @flow.
func (p *parser) flowError(err *CompileError) *CompileError {
	l := p.lex
	if p.typescript || !l.commented || !strings.Contains(l.src[l.comment.Start:l.comment.End], "@flow") {
		return err
	}
	return parseErrorAt("Flow is not supported", l.comment.Start)
}

// noteModuleCode records an import or export declaration in JavaScript
// that top reports is outside the program body.
func (p *parser) noteModuleCode(top bool) {
	if !top && !p.typescript {
		p.moduleCode = true
	}
}
