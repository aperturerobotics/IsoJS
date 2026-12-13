package hostfunc

// Namespace represents a lazy path-addressed object of host functions.
type Namespace struct {
	keysFn    NamespaceKeysFunc
	resolveFn NamespaceResolveFunc
}

// NewNamespace creates a Namespace from keys and resolve callbacks.
func NewNamespace(keys NamespaceKeysFunc, resolve NamespaceResolveFunc) *Namespace {
	return &Namespace{
		keysFn:    keys,
		resolveFn: resolve,
	}
}

// Keys lists the member names under path.
func (n *Namespace) Keys(path []HostString) ([]HostString, *HostValue) {
	return n.keysFn(path)
}

// Resolve resolves path to a HostFunction, DurableFunction, or Failure.
func (n *Namespace) Resolve(path []HostString) Resolved {
	return n.resolveFn(path)
}

// String implements fmt.Stringer.
func (n *Namespace) String() string {
	return "[Namespace]"
}
