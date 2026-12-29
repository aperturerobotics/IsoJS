// Package web implements URL, URLSearchParams and Headers on the VM, ported
// from psychoscript's builtins/web.rs. Each object is a vm.ObjHost whose Data
// payload is defined here; the VM reaches the payload only through the
// interfaces it declares (Tagged, Texted, Inspected, JSONValued and
// ExoticSource), so this package owns every piece of web state.
package web

import (
	"strconv"

	jsbytes "github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/vm"
)

// protos are the prototypes Setup installs, which the constructors close
// over to build linked objects.
type protos struct {
	// url is URL.prototype.
	url vm.ID
	// params is URLSearchParams.prototype.
	params vm.ID
	// headers is Headers.prototype.
	headers vm.ID
}

// Setup installs the URL, URLSearchParams and Headers globals with their
// prototypes, then crypto and structuredClone, in psychoscript's setup order.
func Setup(m *vm.VM) {
	// Make the three prototype objects, then install each global in order.
	p := &protos{
		url:     m.Plain(m.Realm.ObjectProto),
		params:  m.Plain(m.Realm.ObjectProto),
		headers: m.Plain(m.Realm.ObjectProto),
	}
	m.Realm.URLProto, m.Realm.SearchParamsProto, m.Realm.HeadersProto = p.url, p.params, p.headers
	setupURL(m, p)
	setupParams(m, p)
	setupHeaders(m, p)
	setupGlobals(m)

	// Register snapshot restorers for URL, URLSearchParams, and Headers payloads.
	m.RegisterHostSnapshot("web.URL", restoreURLSnapshot)
	m.RegisterHostSnapshot("web.URLSearchParams", restoreParamsSnapshot)
	m.RegisterHostSnapshot("web.Headers", restoreHeadersSnapshot)
}

// methodSpec is one prototype or static method: its name, length and body.
type methodSpec struct {
	name   string
	length int
	fn     vm.HostFn
}

// defineMethods defines each spec on target in order.
func defineMethods(m *vm.VM, target vm.ID, specs []methodSpec) {
	m.ReserveProps(target, len(specs))
	for _, s := range specs {
		m.Method(target, s.name, s.length, s.fn)
	}
}

// aliasIterator makes proto's Symbol.iterator the same function as its
// entries method.
func aliasIterator(m *vm.VM, proto vm.ID) {
	entries := m.GetObj(proto, m.Atoms.Intern("entries"))
	m.DefineHidden(proto, vm.SymIterator, entries)
}

// requiresNew throws psychoscript's TypeError for a constructor called
// without new.
func requiresNew(m *vm.VM, this vm.Value, name string) error {
	if this.Kind == vm.KindUninit {
		return nil
	}
	return m.ThrowTypeError("Constructor " + name + " requires 'new'.")
}

// requiresArgs throws when fewer than n arguments were passed to what.name.
func requiresArgs(m *vm.VM, args []vm.Value, what, name string, n int) error {
	if len(args) >= n {
		return nil
	}
	s := "s"
	if n == 1 {
		s = ""
	}
	return m.ThrowTypeError(what + "." + name + " requires " + strconv.Itoa(n) + " argument" + s + ".")
}

// builtinString converts v to text without program code, as psychoscript's
// builtin_string does: an object with no text of its own is "[object Tag]".
func builtinString(m *vm.VM, v vm.Value) (string, error) {
	return jsbytes.BuiltinString(m, v)
}

// strArg is argument i converted by builtinString, as Headers take names and
// values.
func strArg(m *vm.VM, args []vm.Value, i int) (string, error) {
	return builtinString(m, vm.Arg(args, i))
}

// usvText is v as a USVString, as URL and URLSearchParams take it: each lone
// surrogate becomes U+FFFD.
func usvText(m *vm.VM, v vm.Value) (string, error) {
	s, err := builtinString(m, v)
	return vm.HostText(s), err
}

// usvArg is argument i as a USVString.
func usvArg(m *vm.VM, args []vm.Value, i int) (string, error) {
	return usvText(m, vm.Arg(args, i))
}

// usvPair is a name and value as URLSearchParams keeps them (USVStrings);
// Headers check the text as given.
func usvPair(headers bool, name, value string) Pair {
	if headers {
		return Pair{Name: name, Value: value}
	}
	return Pair{Name: vm.HostText(name), Value: vm.HostText(value)}
}

// jsText is plain UTF-8 kept by a web object as a string value again.
func jsText(m *vm.VM, s string) vm.Value {
	return m.StrVal(jsbytes.ExternalText(s))
}

// isRuntimeReference reports whether v is an object other than an ordinary
// object, an array or an error, as psychoscript's is_runtime_reference. A
// RegExp is an ordinary object carrying its payload here but its own kind
// there, so an ordinary object with a payload counts as a reference.
func isRuntimeReference(m *vm.VM, v vm.Value) bool {
	if v.Kind != vm.KindObj {
		return false
	}
	obj := m.Obj(v.Obj())
	switch obj.Kind {
	case vm.ObjOrdinary:
		return obj.Data() != nil
	case vm.ObjArray, vm.ObjError:
		return false
	}
	return true
}

// pairsLabel names the constructor reading pairs in its messages.
func pairsLabel(headers bool) string {
	if headers {
		return "new Headers(...)"
	}
	return "new URLSearchParams(...)"
}

// readPairs reads init's [name, value] pairs as psychoscript's read_pairs
// does: an iterable is walked pair by pair, each pair walked part by part
// with each part converted to a string as it is read, and only once every
// pair is read are their lengths checked; any other object gives its own
// enumerable entries.
func readPairs(m *vm.VM, init vm.Value, headers bool) ([]Pair, error) {
	// Walk an iterable of iterable pairs.
	if m.IsIterable(init) {
		var rows [][]string
		err := m.ForOf(init, func(pair vm.Value) error {
			// Require each pair to be an iterable that is not a string, and read
			// its parts as strings.
			if !m.IsIterable(pair) || pair.Kind == vm.KindStr {
				return m.ThrowTypeError(pairsLabel(headers) + " expects iterable [name, value] pairs.")
			}
			var parts []string
			err := m.ForOf(pair, func(part vm.Value) error {
				s, err := m.ToString(part)
				parts = append(parts, s)
				return err
			})
			rows = append(rows, parts)
			return err
		})
		if err != nil {
			return nil, err
		}
		out := make([]Pair, 0, len(rows))
		for _, r := range rows {
			if len(r) != 2 {
				return nil, m.ThrowTypeError(pairsLabel(headers) + " expects iterable [name, value] pairs.")
			}
			out = append(out, usvPair(headers, r[0], r[1]))
		}
		return out, nil
	}

	// Refuse primitives and runtime references that are not iterable.
	if init.Kind != vm.KindObj || isRuntimeReference(m, init) {
		switch {
		case headers:
			return nil, m.ThrowTypeError("new Headers(...) expects a record of names to values, iterable [name, value] pairs, or Headers.")
		case !isRuntimeReference(m, init):
			return nil, m.ThrowTypeError("new URLSearchParams(...) expects a query string, data object, iterable pairs, or URLSearchParams.")
		}
		return nil, m.ThrowTypeError("new URLSearchParams(...) expects a query string, data object, or synchronous iterable pairs.")
	}

	// A record gives its own enumerable entries.
	keys := m.OwnKeys(init.Obj())
	out := make([]Pair, 0, len(keys))
	for _, k := range keys {
		// A built-in cannot call a program getter, as psychoscript refuses.
		if m.ProgramGetter(init.Obj(), k) {
			return nil, m.UnreachableAccessor(k)
		}
		value, err := builtinString(m, m.GetObj(init.Obj(), k))
		if err != nil {
			return nil, err
		}
		out = append(out, usvPair(headers, m.Atoms.Text(k), value))
	}
	return out, nil
}

// pairsForEach calls args[0] with each pair's value, name and this, with
// args[1] as the receiver.
func pairsForEach(m *vm.VM, this vm.Value, args []vm.Value, pairs []Pair, label string) (vm.Value, error) {
	// Require a callback, then call it with each pair's value, name and the
	// object.
	f := vm.Arg(args, 0)
	if err := m.RequireCallback(f, label); err != nil {
		return vm.Undef(), err
	}
	thisArg := vm.Arg(args, 1)
	for _, p := range pairs {
		if _, err := m.Invoke(f, thisArg, []vm.Value{jsText(m, p.Value), jsText(m, p.Name), this}); err != nil {
			return vm.Undef(), err
		}
	}
	return vm.Undef(), nil
}

// pairStep is one item of an iterator over pair, shaped by kind.
func pairStep(m *vm.VM, pair Pair, kind vm.IterKind) vm.Value {
	switch kind {
	case vm.IterKeys:
		return jsText(m, pair.Name)
	case vm.IterValues:
		return jsText(m, pair.Value)
	default:
		return vm.ObjValue(m.NewPair(jsText(m, pair.Name), jsText(m, pair.Value)))
	}
}
