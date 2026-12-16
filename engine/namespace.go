package engine

import (
	"encoding/json"

	"github.com/aperturerobotics/isojs/hostfunc"
	"github.com/aperturerobotics/isojs/vm"
)

// namespace.go is the host side of a namespace global, as psychoscript
// 0.9.0 keeps it: the global is a root reference named by its label, a call
// through a path resolves the path with the host and calls what it finds,
// and listing a path's keys asks the host for them.

// namespaceFromHost records namespace ns installed at label and returns its
// root reference. Only a global may be a namespace.
func namespaceFromHost(b *HostBoundary, ns *hostfunc.Namespace, label string) (vm.Value, *thrown) {
	// Refuse a namespace anywhere but a global, then record it by its root.
	v := b.v
	if !b.installing || ns == nil {
		return vm.UndefValue(), &thrown{v.TypeError(label + " produced a namespace, which the program cannot hold.")}
	}
	root := v.Atoms.Intern(label)
	b.namespaces[root] = ns
	return v.NsRef(vm.NsPath{Name: root, Root: true}), nil
}

// nsPath returns reference id's namespace, its host path and its label.
func nsPath(b *HostBoundary, id vm.Id) (*hostfunc.Namespace, []hostfunc.HostString, string) {
	// Walk the reference to its root, then label each key as a member.
	v := b.v
	root, keys := v.NsPathOf(id)
	label := v.Atoms.Text(root)
	path := make([]hostfunc.HostString, len(keys))
	for i, k := range keys {
		key := v.Atoms.Text(k)
		path[i] = hostfunc.NewHostString(key)
		label = pushMember(label, key)
	}
	return b.namespaces[root], path, label
}

// pushMember appends key to label as a member: .key for an ASCII
// identifier, else ["key"] with the key as JSON.
func pushMember(label, key string) string {
	if asciiIdent(key) {
		return label + "." + key
	}
	q, _ := json.Marshal(key)
	return label + "[" + string(q) + "]"
}

// asciiIdent reports whether s is an ASCII identifier.
func asciiIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := c == '_' || c == '$' || (c|0x20 >= 'a' && c|0x20 <= 'z') || (i > 0 && c >= '0' && c <= '9')
		if !ok {
			return false
		}
	}
	return true
}

// callNamespace calls the function at reference id's path with args: a
// path the host has nothing at throws its failure at the call.
func callNamespace(b *HostBoundary, id vm.Id, args []vm.Value) vm.Res {
	// Resolve the path: a durable function runs as an async one.
	v := b.v
	ns, path, label := nsPath(b, id)
	if ns == nil {
		return vm.ErrRes(v.TypeError(label + " is not a function."))
	}
	r := ns.Resolve(path)
	f := r.Function
	if r.Kind == hostfunc.ResolvedDurable && r.Durable != nil {
		f = r.Durable.AsAsync()
	}

	// Call what the path names, or throw the host's failure at the call.
	if r.Kind != hostfunc.ResolvedMissing && f != nil {
		out, err := callHost(b, f, label, args)
		if err != nil {
			return vm.ErrRes(v.ErrorValue(err))
		}
		return vm.Ok(out)
	}
	e := failureValue(v, r.Missing)
	v.LocateAt(e)
	return vm.ErrRes(e)
}

// namespaceKeys lists the keys under reference id's path: what the host
// fails with is thrown, a failure as its error.
func namespaceKeys(b *HostBoundary, id vm.Id) ([]string, error) {
	// Ask the host, then make its failure the program's.
	v := b.v
	ns, path, label := nsPath(b, id)
	if ns == nil {
		return nil, nil
	}
	keys, fail := ns.Keys(path)
	if fail != nil {
		return nil, v.Throw(thrownValue(b, fail, label))
	}
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = runText(k)
	}
	return out, nil
}
