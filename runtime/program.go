package runtime

import (
	"context"
)

// Program holds a prepared run ready for synchronous or asynchronous execution.
type Program struct {
	rt      Runtime
	source  string
	options ProgramOptions
	run     *Run
}

// Run executes the prepared program synchronously.
func (p *Program) Run() Outcome {
	// Compile first, then instantiate globals and return the run outcome.
	_, err := p.rt.CompileWith(p.source, NewCompileOptions().Typescript(p.options.typescript))
	if err != nil {
		diag := err.(Diagnostic)
		return Outcome{
			Result:   NullData(),
			Err:      &diag,
			Metadata: p.run.Metadata(),
		}
	}
	_ = p.rt.GlobalsFor(p.run)
	return Outcome{
		Result:   NullData(),
		Metadata: p.run.Metadata(),
	}
}

// RunAsync executes the prepared program, returning ErrInterrupted if ctx is canceled.
func (p *Program) RunAsync(ctx context.Context) (Outcome, error) {
	if err := ctx.Err(); err != nil {
		return Outcome{}, ErrInterrupted
	}
	return p.Run(), nil
}
