package vm

// FuncText returns the text Function.prototype.toString gives function id,
// ported from psychoscript's function_text: a program function's source as
// written, and for a built-in, host or bound function, which keeps no source,
// "function NAME() { [native code] }" with its name property.
func (v *Vm) FuncText(id Id) (string, error) {
	// A closure whose prototype kept its program text gives that span.
	obj := v.Heap.Get(id)
	if obj.Kind == ObjClosure && obj.Closure() != nil {
		p := obj.Closure().Proto
		if p.Src != nil && p.Span[0] < p.Span[1] && int(p.Span[1]) <= len(*p.Src) {
			return (*p.Src)[p.Span[0]:p.Span[1]], nil
		}
	}

	// Anything else is native code under its current name.
	nv, err := v.Get(id, v.Names.Name)
	if err != nil {
		return "", err
	}
	name := ""
	if nv.Kind == KindStr {
		name = v.Text(nv.Str())
	}
	return "function " + name + "() { [native code] }", nil
}
