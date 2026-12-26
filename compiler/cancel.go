package compiler

import "context"

// cancelInterval is how many steps a compile takes between two looks at its
// context: a step is one token, syntax tree node or instruction. An interval
// takes well under a millisecond, except where a table of a large module grows:
// on a module of 25 MB the longest took 69 ms.
const cancelInterval = 1024

// cancelCheck stops a compile whose context has ended. Every pass over the
// source, the syntax tree or the bytecode counts its steps on the compile's one
// cancelCheck. A nil cancelCheck never stops anything.
type cancelCheck struct {
	// ctx is the compile's context.
	ctx context.Context
	// left is the number of steps until the next look at ctx.
	left int
}

// compileCanceled is what cancelCheck panics with. The passes recurse through
// the syntax tree, and most report no error to their callers, so a panic that
// CompileContext recovers ends each of them at once, and no pass can take a
// cancellation for a syntax error and read on.
type compileCanceled struct {
	// err is the context's error.
	err error
}

// newCancelCheck returns the check for a compile under ctx, or nil when ctx
// is nil or can never end.
func newCancelCheck(ctx context.Context) *cancelCheck {
	if ctx == nil || ctx.Done() == nil {
		return nil
	}
	return &cancelCheck{ctx: ctx, left: cancelInterval}
}

// canceledBy returns the context's error when r, what a deferred function
// recovered, is a cancellation, and nil when r is nil. It panics again with
// anything else.
func canceledBy(r any) error {
	switch r := r.(type) {
	case nil:
		return nil
	case compileCanceled:
		return r.err
	default:
		panic(r)
	}
}

// parseScript parses source as a script under ctx, with the grammar only and
// without the early errors or scope analysis Compile applies. It returns nil
// when source is blank or does not parse, and ctx's error once ctx ends.
func parseScript(ctx context.Context, source string) (ast *ProgramAST, err error) {
	// Turn the parser's cancellation into the error.
	defer func() {
		if cerr := canceledBy(recover()); cerr != nil {
			ast, err = nil, cerr
		}
	}()

	// Parse, unless ctx has ended already, and give up on a syntax error.
	cancel := newCancelCheck(ctx)
	if cancel != nil {
		cancel.look()
	}
	if isBlankSource(source) {
		return nil, nil
	}
	p := newParser(source, false, false, false)
	p.cancel = cancel
	ast, cerr := p.parseProgram()
	if cerr != nil {
		return nil, nil
	}
	return ast, nil
}

// step counts one step and looks at the context when the interval is over.
func (c *cancelCheck) step() {
	if c == nil {
		return
	}
	if c.left--; c.left <= 0 {
		c.look()
	}
}

// look panics with compileCanceled when the context has ended, and otherwise
// starts the next interval.
func (c *cancelCheck) look() {
	if err := c.ctx.Err(); err != nil {
		panic(compileCanceled{err})
	}
	c.left = cancelInterval
}
