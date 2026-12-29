package web

import (
	"slices"

	"github.com/aperturerobotics/isojs/vm"
)

// paramsData is the payload of a URLSearchParams object.
type paramsData struct {
	// list is the name-value pairs in order, as USVStrings.
	list []Pair
	// url is the URL whose query list mirrors, or vm.NoID for a standalone
	// object; each change to list is written back into its query.
	url vm.ID
}

// JSTag is the Object.prototype.toString tag of a URLSearchParams.
func (*paramsData) JSTag() string { return "URLSearchParams" }

// JSText is the serialized query, as builtin_string gives it.
func (d *paramsData) JSText(*vm.VM) string { return Serialize(d.list) }

// JSInspect is the console form, the serialized query.
func (d *paramsData) JSInspect(*vm.VM) string { return Serialize(d.list) }

// ExoticStep is item pos of a live iterator over the list.
func (d *paramsData) ExoticStep(m *vm.VM, pos int, kind vm.IterKind) (vm.Value, bool) {
	if pos < 0 || pos >= len(d.list) {
		return vm.Undef(), false
	}
	return pairStep(m, d.list[pos], kind), true
}

// IterTag is the tag of an iterator over a URLSearchParams.
func (*paramsData) IterTag() string { return "URLSearchParams Iterator" }

// setupParams installs URLSearchParams with its size accessor and methods.
func setupParams(m *vm.VM, p *protos) {
	// Define the constructor and the size accessor, then the methods, and make
	// entries the default iterator.
	m.Ctor("URLSearchParams", 0, func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return paramsCtor(m, p, this, args)
	}, p.params, vm.Undef())
	size := m.NativeFunction("get size", 0, func(m *vm.VM, this vm.Value, _ []vm.Value, callee vm.ID) (vm.Value, error) {
		d, ok := paramsOf(m, this)
		if !ok {
			return vm.Undef(), m.AccessorIncompatible(callee, p.params, "size", this)
		}
		return vm.NumVal(float64(len(d.list))), nil
	}, vm.Undef())
	m.DefineAccessor(p.params, m.Atoms.Intern("size"), size, vm.Undef())
	defineMethods(m, p.params, []methodSpec{
		{"append", 2, paramsAppend},
		{"delete", 1, paramsDelete},
		{"get", 1, paramsGet},
		{"getAll", 1, paramsGetAll},
		{"has", 1, paramsHas},
		{"set", 2, paramsSet},
		{"sort", 0, paramsSort},
		{"keys", 0, paramsIter("keys", vm.IterKeys)},
		{"values", 0, paramsIter("values", vm.IterValues)},
		{"entries", 0, paramsIter("entries", vm.IterEntries)},
		{"toString", 0, paramsToString},
		{"forEach", 1, paramsForEach},
	})
	aliasIterator(m, p.params)
}

// paramsOf returns v's URLSearchParams payload when v is one.
func paramsOf(m *vm.VM, v vm.Value) (*paramsData, bool) {
	data, ok := m.HostData(v)
	if !ok {
		return nil, false
	}
	d, ok := data.(*paramsData)
	return d, ok
}

// thisParams returns the payload of receiver this of
// URLSearchParams.prototype.name.
func thisParams(m *vm.VM, this vm.Value, name string) (*paramsData, error) {
	if d, ok := paramsOf(m, this); ok {
		return d, nil
	}
	return nil, m.ThrowIncompatible("URLSearchParams.prototype."+name, this)
}

// update writes d's list back into the query of the URL it belongs to; an
// empty list removes the query.
func (d *paramsData) update(m *vm.VM) {
	if d.url == vm.NoID {
		return
	}
	if u, ok := urlOf(m, vm.ObjVal(d.url)); ok {
		u.url.SetQuery(Serialize(d.list))
	}
}

// paramsCtor is new URLSearchParams(init): a query string, a primitive's
// text, a copy of another URLSearchParams, or pairs read from an object.
func paramsCtor(m *vm.VM, p *protos, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Require new, then read the list by the kind of init.
	if err := requiresNew(m, this, "URLSearchParams"); err != nil {
		return vm.Undef(), err
	}
	init := vm.Arg(args, 0)
	var list []Pair
	switch init.Kind {
	case vm.KindUndef:
	case vm.KindStr:
		list = parseQuery(vm.HostText(m.Text(init.Str())))
	case vm.KindNull, vm.KindNum, vm.KindBool:
		s, err := builtinString(m, init)
		if err != nil {
			return vm.Undef(), err
		}
		list = parseQuery(s)
	default:
		if src, ok := paramsOf(m, init); ok {
			list = slices.Clone(src.list)
			break
		}
		var err error
		if list, err = readPairs(m, init, false); err != nil {
			return vm.Undef(), err
		}
	}
	return vm.ObjVal(m.NewHost(p.params, &paramsData{list: list, url: vm.NoID})), nil
}

// paramsAppend is URLSearchParams.prototype.append(name, value).
func paramsAppend(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Find the list, convert the value, and add the pair.
	d, k, err := paramsKeyed(m, this, args, "append", 2)
	if err != nil {
		return vm.Undef(), err
	}
	v, err := usvArg(m, args, 1)
	if err != nil {
		return vm.Undef(), err
	}
	d.list = append(d.list, Pair{Name: k, Value: v})
	d.update(m)
	return vm.Undef(), nil
}

// paramsKeyed checks the argument count and receiver of method name and
// converts its name argument.
func paramsKeyed(m *vm.VM, this vm.Value, args []vm.Value, name string, n int) (*paramsData, string, error) {
	// Check the argument count and the receiver, and convert the name.
	if err := requiresArgs(m, args, "URLSearchParams", name, n); err != nil {
		return nil, "", err
	}
	d, err := thisParams(m, this, name)
	if err != nil {
		return nil, "", err
	}
	k, err := usvArg(m, args, 0)
	return d, k, err
}

// optionalValue converts the optional value argument of delete and has:
// present false when it is undefined.
func optionalValue(m *vm.VM, args []vm.Value) (value string, present bool, err error) {
	if vm.Arg(args, 1).Kind == vm.KindUndef {
		return "", false, nil
	}
	value, err = usvArg(m, args, 1)
	return value, true, err
}

// paramsDelete is URLSearchParams.prototype.delete(name, value).
func paramsDelete(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Find the list and the optional value, and drop the pairs that match.
	d, k, err := paramsKeyed(m, this, args, "delete", 1)
	if err != nil {
		return vm.Undef(), err
	}
	v, hasV, err := optionalValue(m, args)
	if err != nil {
		return vm.Undef(), err
	}
	d.list = slices.DeleteFunc(d.list, func(e Pair) bool {
		return e.Name == k && (!hasV || e.Value == v)
	})
	d.update(m)
	return vm.Undef(), nil
}

// paramsGet is URLSearchParams.prototype.get(name): the first value, or null.
func paramsGet(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	d, k, err := paramsKeyed(m, this, args, "get", 1)
	if err != nil {
		return vm.Undef(), err
	}
	for _, e := range d.list {
		if e.Name == k {
			return jsText(m, e.Value), nil
		}
	}
	return vm.NullVal(), nil
}

// paramsGetAll is URLSearchParams.prototype.getAll(name).
func paramsGetAll(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Collect the values stored under the name.
	d, k, err := paramsKeyed(m, this, args, "getAll", 1)
	if err != nil {
		return vm.Undef(), err
	}
	var items []vm.Value
	for _, e := range d.list {
		if e.Name == k {
			items = append(items, jsText(m, e.Value))
		}
	}
	return m.NewArray(items), nil
}

// paramsHas is URLSearchParams.prototype.has(name, value).
func paramsHas(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Find the list and the optional value, and report whether a pair matches.
	d, k, err := paramsKeyed(m, this, args, "has", 1)
	if err != nil {
		return vm.Undef(), err
	}
	v, hasV, err := optionalValue(m, args)
	if err != nil {
		return vm.Undef(), err
	}
	return vm.BoolVal(slices.ContainsFunc(d.list, func(e Pair) bool {
		return e.Name == k && (!hasV || e.Value == v)
	})), nil
}

// paramsSet is URLSearchParams.prototype.set(name, value).
func paramsSet(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Find the list, convert the value, and replace the pair.
	d, k, err := paramsKeyed(m, this, args, "set", 2)
	if err != nil {
		return vm.Undef(), err
	}
	v, err := usvArg(m, args, 1)
	if err != nil {
		return vm.Undef(), err
	}
	d.list = setPair(d.list, k, v)
	d.update(m)
	return vm.Undef(), nil
}

// paramsSort is URLSearchParams.prototype.sort: a stable sort by name in
// UTF-16 code unit order.
func paramsSort(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	// Sort the pairs by name in UTF-16 order and update the URL.
	d, err := thisParams(m, this, "sort")
	if err != nil {
		return vm.Undef(), err
	}
	slices.SortStableFunc(d.list, func(a, b Pair) int { return compareUTF16(a.Name, b.Name) })
	d.update(m)
	return vm.Undef(), nil
}

// paramsForEach is URLSearchParams.prototype.forEach(callback, thisArg) over
// a copy of the list.
func paramsForEach(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	if err := requiresArgs(m, args, "URLSearchParams", "forEach", 1); err != nil {
		return vm.Undef(), err
	}
	d, err := thisParams(m, this, "forEach")
	if err != nil {
		return vm.Undef(), err
	}
	return pairsForEach(m, this, args, slices.Clone(d.list), "URLSearchParams.forEach")
}

// paramsToString is URLSearchParams.prototype.toString.
func paramsToString(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	d, err := thisParams(m, this, "toString")
	if err != nil {
		return vm.Undef(), err
	}
	return jsText(m, Serialize(d.list)), nil
}

// paramsIter is the keys, values or entries method: a live iterator.
//
//go:noinline
func paramsIter(name string, kind vm.IterKind) vm.HostFn {
	return func(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		if _, err := thisParams(m, this, name); err != nil {
			return vm.Undef(), err
		}
		return m.NewExoticIter(this.Obj(), kind), nil
	}
}

// TraceRefs passes the collector the URL the params belong to, if any.
func (d *paramsData) TraceRefs(visit func(vm.Value)) {
	if d.url != vm.NoID {
		visit(vm.ObjVal(d.url))
	}
}

// JSHostSnapshot encodes the search parameter pairs and linked URL object id.
func (d *paramsData) JSHostSnapshot() vm.HostSnapshot {
	strs := make([]string, 0, 2*len(d.list))
	for _, p := range d.list {
		strs = append(strs, p.Name, p.Value)
	}
	return vm.HostSnapshot{
		Kind: "web.URLSearchParams",
		Refs: []vm.Id{d.url},
		Strs: strs,
	}
}

// restoreParamsSnapshot rebuilds a paramsData payload from its validated HostSnapshot.
func restoreParamsSnapshot(hs vm.HostSnapshot) (any, error) {
	if len(hs.Refs) != 1 || len(hs.Strs)%2 != 0 {
		return nil, vm.ErrSnapshotCorrupt
	}
	list := make([]Pair, len(hs.Strs)/2)
	for i := range list {
		list[i] = Pair{Name: hs.Strs[2*i], Value: hs.Strs[2*i+1]}
	}
	return &paramsData{list: list, url: hs.Refs[0]}, nil
}

// _ is a type assertion.
var _ vm.HostSnapshotted = (*paramsData)(nil)
