package modules

// EvalContext provides host function helpers and compiled module evaluation.
type EvalContext struct {
	// EvalCompiledFn evaluates a compiled module for EvalCompiled.
	EvalCompiledFn func(mod CompiledModule) (HostValue, error)
}

// EvalCompiled evaluates a compiled module within the current host context.
func (c *EvalContext) EvalCompiled(mod CompiledModule) (HostValue, error) {
	if c != nil && c.EvalCompiledFn != nil {
		return c.EvalCompiledFn(mod)
	}
	return HostValue{Kind: HostString, Str: mod.Code}, nil
}
