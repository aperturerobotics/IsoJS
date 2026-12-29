package web

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/vm"
)

// headersData is the payload of a Headers object.
type headersData struct {
	// list is the lowercased names and normalized values in insertion order.
	list []Pair
}

// JSTag is the Object.prototype.toString tag of Headers.
func (*headersData) JSTag() string { return "Headers" }

// JSONValue is the object of entries JSON.stringify writes for Headers.
func (d *headersData) JSONValue(m *vm.VM) vm.Value {
	o := m.NewObject()
	for _, e := range HeaderEntries(d.list) {
		m.Define(o, m.Atoms.Intern(e.Name), jsText(m, e.Value))
	}
	return vm.ObjVal(o)
}

// JSInspect is the console form, Headers {"name":"value"}, where a repeated
// name (set-cookie) shows its last value.
func (d *headersData) JSInspect(*vm.VM) string {
	// Keep each name once, at its first place, with its last value.
	var names []string
	last := map[string]string{}
	for _, e := range HeaderEntries(d.list) {
		if _, ok := last[e.Name]; !ok {
			names = append(names, e.Name)
		}
		last[e.Name] = e.Value
	}

	// Write the names and values quoted.
	var b strings.Builder
	b.WriteString("Headers {")
	for i, n := range names {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(vm.QuoteString(n))
		b.WriteByte(':')
		b.WriteString(vm.QuoteString(last[n]))
	}
	b.WriteByte('}')
	return b.String()
}

// ExoticStep is item pos of a live iterator over the iteration view.
func (d *headersData) ExoticStep(m *vm.VM, pos int, kind vm.IterKind) (vm.Value, bool) {
	entries := HeaderEntries(d.list)
	if pos < 0 || pos >= len(entries) {
		return vm.Undef(), false
	}
	return pairStep(m, entries[pos], kind), true
}

// IterTag is the tag of an iterator over Headers.
func (*headersData) IterTag() string { return "Headers Iterator" }

// setupHeaders installs Headers with its methods.
func setupHeaders(m *vm.VM, p *protos) {
	m.Ctor("Headers", 0, func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return headersCtor(m, p, this, args)
	}, p.headers, vm.Undef())
	defineMethods(m, p.headers, []methodSpec{
		{"append", 2, headersAppend},
		{"delete", 1, headersDelete},
		{"get", 1, headersGet},
		{"getSetCookie", 0, headersGetSetCookie},
		{"has", 1, headersHas},
		{"set", 2, headersSet},
		{"keys", 0, headersIter("keys", vm.IterKeys)},
		{"values", 0, headersIter("values", vm.IterValues)},
		{"entries", 0, headersIter("entries", vm.IterEntries)},
		{"forEach", 1, headersForEach},
	})
	aliasIterator(m, p.headers)
}

// headerName checks that name is an HTTP token and lowercases it.
func headerName(m *vm.VM, name string) (string, error) {
	if !isHeaderToken(name) {
		return "", m.ThrowTypeError("Invalid header name: '" + name + "'")
	}
	for i := 0; i < len(name); i++ {
		if c := name[i]; c >= 'A' && c <= 'Z' {
			var stack [64]byte
			var buf []byte
			if len(name) <= len(stack) {
				buf = stack[:len(name)]
			} else {
				buf = make([]byte, len(name))
			}
			copy(buf, name[:i])
			for j := i; j < len(name); j++ {
				d := name[j]
				if d >= 'A' && d <= 'Z' {
					d += 'a' - 'A'
				}
				buf[j] = d
			}
			return string(buf), nil
		}
	}
	return name, nil
}

func isHTTPWhitespace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// headerValue trims HTTP whitespace from value and refuses NUL, CR, LF and
// any character past U+00FF.
func headerValue(m *vm.VM, name, value string) (string, error) {
	lo, hi := 0, len(value)
	for lo < hi && isHTTPWhitespace(value[lo]) {
		lo++
	}
	for hi > lo && isHTTPWhitespace(value[hi-1]) {
		hi--
	}
	v := value[lo:hi]
	for i := 0; i < len(v); {
		c := v[i]
		if c < utf8.RuneSelf {
			if c == 0 || c == '\n' || c == '\r' {
				return "", m.ThrowTypeError("Header '" + name + "' has invalid value")
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(v[i:])
		if r > 0xff {
			return "", m.ThrowTypeError("Header '" + name + "' has invalid value")
		}
		i += size
	}
	return v, nil
}

// headersCtor is new Headers(init): pairs read from an object, each name and
// value checked and normalized.
func headersCtor(m *vm.VM, p *protos, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Require new and an object or nothing.
	if err := requiresNew(m, this, "Headers"); err != nil {
		return vm.Undef(), err
	}
	init := vm.Arg(args, 0)
	var pairs []Pair
	switch init.Kind {
	case vm.KindUndef:
	case vm.KindObj:
		var err error
		if pairs, err = readPairs(m, init, true); err != nil {
			return vm.Undef(), err
		}
	default:
		return vm.Undef(), m.ThrowTypeError("new Headers(...) expects a record of names to values, iterable [name, value] pairs, or Headers.")
	}

	// Normalize each pair.
	list := make([]Pair, 0, len(pairs))
	for _, e := range pairs {
		n, err := headerName(m, e.Name)
		if err != nil {
			return vm.Undef(), err
		}
		v, err := headerValue(m, e.Name, e.Value)
		if err != nil {
			return vm.Undef(), err
		}
		list = append(list, Pair{Name: n, Value: v})
	}
	return vm.ObjVal(m.NewHost(p.headers, &headersData{list: list})), nil
}

// thisHeaders returns the payload of receiver this of
// Headers.prototype.name.
func thisHeaders(m *vm.VM, this vm.Value, name string) (*headersData, error) {
	if data, ok := m.HostData(this); ok {
		if d, ok := data.(*headersData); ok {
			return d, nil
		}
	}
	return nil, m.ThrowIncompatible("Headers.prototype."+name, this)
}

// headersNamed checks the argument count and receiver of method name and
// converts and checks its name argument; raw is the name as given.
func headersNamed(m *vm.VM, this vm.Value, args []vm.Value, name string, n int) (d *headersData, raw, key string, err error) {
	// Check the argument count, the receiver and the name argument. A method that
	// takes a value leaves the check of the name until after it converts the
	// value.
	if err = requiresArgs(m, args, "Headers", name, n); err != nil {
		return nil, "", "", err
	}
	if d, err = thisHeaders(m, this, name); err != nil {
		return nil, "", "", err
	}
	if raw, err = strArg(m, args, 0); err != nil {
		return nil, "", "", err
	}
	if n > 1 {
		// A method with a value converts it before checking the name.
		return d, raw, "", nil
	}
	key, err = headerName(m, raw)
	return d, raw, key, err
}

// namedValue converts the value argument of append and set, then checks the
// name and value.
func namedValue(m *vm.VM, args []vm.Value, raw string) (key, value string, err error) {
	if value, err = strArg(m, args, 1); err != nil {
		return "", "", err
	}
	if key, err = headerName(m, raw); err != nil {
		return "", "", err
	}
	value, err = headerValue(m, raw, value)
	return key, value, err
}

// headersAppend is Headers.prototype.append(name, value).
func headersAppend(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Find the headers, convert the name and value, and add the pair.
	d, raw, _, err := headersNamed(m, this, args, "append", 2)
	if err != nil {
		return vm.Undef(), err
	}
	k, v, err := namedValue(m, args, raw)
	if err != nil {
		return vm.Undef(), err
	}
	d.list = append(d.list, Pair{Name: k, Value: v})
	return vm.Undef(), nil
}

// headersDelete is Headers.prototype.delete(name).
func headersDelete(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	d, _, k, err := headersNamed(m, this, args, "delete", 1)
	if err != nil {
		return vm.Undef(), err
	}
	d.list = slices.DeleteFunc(d.list, func(e Pair) bool { return e.Name == k })
	return vm.Undef(), nil
}

// headersGet is Headers.prototype.get(name): the values joined by ", ", or
// null.
func headersGet(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Find the headers and collect the values stored under the name.
	d, _, k, err := headersNamed(m, this, args, "get", 1)
	if err != nil {
		return vm.Undef(), err
	}
	var values []string
	for _, e := range d.list {
		if e.Name == k {
			values = append(values, e.Value)
		}
	}
	if len(values) == 0 {
		return vm.NullVal(), nil
	}
	return jsText(m, strings.Join(values, ", ")), nil
}

// headersGetSetCookie is Headers.prototype.getSetCookie().
func headersGetSetCookie(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	// Find the headers and collect each Set-Cookie value separately.
	d, err := thisHeaders(m, this, "getSetCookie")
	if err != nil {
		return vm.Undef(), err
	}
	var items []vm.Value
	for _, e := range d.list {
		if e.Name == "set-cookie" {
			items = append(items, jsText(m, e.Value))
		}
	}
	return m.NewArray(items), nil
}

// headersHas is Headers.prototype.has(name).
func headersHas(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	d, _, k, err := headersNamed(m, this, args, "has", 1)
	if err != nil {
		return vm.Undef(), err
	}
	return vm.BoolVal(slices.ContainsFunc(d.list, func(e Pair) bool { return e.Name == k })), nil
}

// headersSet is Headers.prototype.set(name, value).
func headersSet(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Find the headers, convert the name and value, and replace the pair.
	d, raw, _, err := headersNamed(m, this, args, "set", 2)
	if err != nil {
		return vm.Undef(), err
	}
	k, v, err := namedValue(m, args, raw)
	if err != nil {
		return vm.Undef(), err
	}
	d.list = setPair(d.list, k, v)
	return vm.Undef(), nil
}

// headersForEach is Headers.prototype.forEach(callback, thisArg) over the
// iteration view.
func headersForEach(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	if err := requiresArgs(m, args, "Headers", "forEach", 1); err != nil {
		return vm.Undef(), err
	}
	d, err := thisHeaders(m, this, "forEach")
	if err != nil {
		return vm.Undef(), err
	}
	return pairsForEach(m, this, args, HeaderEntries(d.list), "Headers.forEach")
}

// headersIter is the keys, values or entries method: a live iterator.
//
//go:noinline
func headersIter(name string, kind vm.IterKind) vm.HostFn {
	return func(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		if _, err := thisHeaders(m, this, name); err != nil {
			return vm.Undef(), err
		}
		return m.NewExoticIter(this.Obj(), kind), nil
	}
}

// TraceRefs is empty: a Headers object holds Go strings only.
func (*headersData) TraceRefs(func(vm.Value)) {}

// JSHostSnapshot encodes the header name-value pairs in insertion order.
func (d *headersData) JSHostSnapshot() vm.HostSnapshot {
	strs := make([]string, 0, 2*len(d.list))
	for _, p := range d.list {
		strs = append(strs, p.Name, p.Value)
	}
	return vm.HostSnapshot{
		Kind: "web.Headers",
		Strs: strs,
	}
}

// restoreHeadersSnapshot rebuilds a headersData payload from its validated HostSnapshot.
func restoreHeadersSnapshot(hs vm.HostSnapshot) (any, error) {
	if len(hs.Strs)%2 != 0 {
		return nil, vm.ErrSnapshotCorrupt
	}
	list := make([]Pair, len(hs.Strs)/2)
	for i := range list {
		list[i] = Pair{Name: hs.Strs[2*i], Value: hs.Strs[2*i+1]}
	}
	return &headersData{list: list}, nil
}

// _ is a type assertion.
var _ vm.HostSnapshotted = (*headersData)(nil)
