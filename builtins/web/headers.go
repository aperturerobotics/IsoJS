package web

import (
	"fmt"
	"sort"
	"strings"

	"github.com/aperturerobotics/isojs/convert"
)

// HeaderList stores lowercased HTTP header names and normalized values in insertion order.
type HeaderList struct {
	List []Pair
}

const headerTokenSymbols = "!#$%&'*+-.^_|~"

// isHeaderToken reports whether name is a non-empty RFC 7230 HTTP token.
func isHeaderToken(name string) bool {
	// Verify every byte is an ASCII alphanumeric or allowed HTTP token punctuation.
	if len(name) == 0 {
		return false
	}
	for i := 0; i < len(name); i++ {
		b := name[i]
		isAlphaNum := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
		if isAlphaNum || b == 0x60 {
			continue
		}
		if strings.IndexByte(headerTokenSymbols, b) == -1 {
			return false
		}
	}
	return true
}

func headerName(vm *VM, name string) (string, error) {
	if !isHeaderToken(name) {
		return "", vm.TypeError(fmt.Sprintf("Invalid header name: '%s'", name))
	}
	return strings.ToLower(name), nil
}

func headerValue(vm *VM, name, value string) (string, error) {
	// Trim HTTP whitespace and reject NUL, CR, LF, or non-ByteString (> 0xFF) characters.
	v := strings.Trim(value, "\t\n\r ")
	for _, r := range v {
		if r == 0 || r == '\n' || r == '\r' || r > 0xff {
			return "", vm.TypeError(fmt.Sprintf("Header '%s' has invalid value", name))
		}
	}
	return v, nil
}

// HeaderEntries returns the canonical iteration view of a header list:
// non-set-cookie names sorted lexicographically with values joined by ", ",
// followed by each set-cookie entry individually in insertion order.
func HeaderEntries(list []Pair) []Pair {
	// Partition entries in a single O(n) pass into grouped headers and set-cookie entries.
	grouped := make(map[string][]string, len(list))
	var setCookies []string
	for _, p := range list {
		if p.Name == "set-cookie" {
			setCookies = append(setCookies, p.Value)
			continue
		}
		grouped[p.Name] = append(grouped[p.Name], p.Value)
	}

	// Sort unique non-set-cookie names in ascending byte order.
	names := make([]string, 0, len(grouped))
	for k := range grouped {
		names = append(names, k)
	}
	sort.Strings(names)

	// Emit combined header values followed by individual set-cookie entries.
	out := make([]Pair, 0, len(names)+len(setCookies))
	for _, n := range names {
		out = append(out, Pair{Name: n, Value: strings.Join(grouped[n], ", ")})
	}
	for _, sc := range setCookies {
		out = append(out, Pair{Name: "set-cookie", Value: sc})
	}
	return out
}

func headersMut(vm *VM, id ObjID) *HeaderList {
	return vm.Obj(id).Headers
}

// NewHeaders allocates a Headers object over already-lowercased and normalized pairs.
func NewHeaders(vm *VM, list []Pair) Value {
	Setup(vm)
	return ObjVal(vm.Alloc(&Obj{
		Proto:   vm.Std.HeadersProto,
		Kind:    KindHeaders,
		Headers: &HeaderList{List: list},
	}))
}

func finishHeaders(vm *VM, pairs []Pair) (Value, error) {
	// Validate and normalize every name-value pair before constructing the Headers object.
	list := make([]Pair, 0, len(pairs))
	for _, p := range pairs {
		n, err := headerName(vm, p.Name)
		if err != nil {
			return Undef(), err
		}
		v, err := headerValue(vm, p.Name, p.Value)
		if err != nil {
			return Undef(), err
		}
		list = append(list, Pair{Name: n, Value: v})
	}
	return NewHeaders(vm, list), nil
}

func headersCtor(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	if err := requiresNew(vm, this, "Headers"); err != nil {
		return Undef(), err
	}
	init := arg(args, 0)
	switch init.Kind {
	case ValUndef:
		return finishHeaders(vm, nil)
	case ValObj:
		pairs, err := readPairs(vm, init, true)
		if err != nil {
			return Undef(), err
		}
		return finishHeaders(vm, pairs)
	default:
		return Undef(), vm.TypeError("new Headers(...) expects a record of names to values, iterable [name, value] pairs, or Headers.")
	}
}

func thisHeaders(vm *VM, this Value, name string) (ObjID, error) {
	if id, ok := this.AsObj(); ok {
		if o := vm.Obj(id); o != nil && o.Kind == KindHeaders {
			return id, nil
		}
	}
	return 0, incompatible(vm, "Headers.prototype."+name, this)
}

func headersAppend(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	// Validate receiver and arguments.
	if err := requiresArgs(vm, args, "Headers", "append", 2); err != nil {
		return Undef(), err
	}
	id, err := thisHeaders(vm, this, "append")
	if err != nil {
		return Undef(), err
	}
	k, err := strArg(vm, args, 0)
	if err != nil {
		return Undef(), err
	}
	v, err := strArg(vm, args, 1)
	if err != nil {
		return Undef(), err
	}

	// Normalize name and value, then append.
	n, err := headerName(vm, k)
	if err != nil {
		return Undef(), err
	}
	nv, err := headerValue(vm, k, v)
	if err != nil {
		return Undef(), err
	}
	h := headersMut(vm, id)
	h.List = append(h.List, Pair{Name: n, Value: nv})
	return Undef(), nil
}

func headersDelete(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	// Validate receiver and header name.
	if err := requiresArgs(vm, args, "Headers", "delete", 1); err != nil {
		return Undef(), err
	}
	id, err := thisHeaders(vm, this, "delete")
	if err != nil {
		return Undef(), err
	}
	k, err := strArg(vm, args, 0)
	if err != nil {
		return Undef(), err
	}
	n, err := headerName(vm, k)
	if err != nil {
		return Undef(), err
	}

	// Compact out matching entries in a single pass.
	h := headersMut(vm, id)
	kept := h.List[:0]
	for _, entry := range h.List {
		if entry.Name != n {
			kept = append(kept, entry)
		}
	}
	h.List = kept
	return Undef(), nil
}

func headersGet(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	// Validate receiver and header name.
	if err := requiresArgs(vm, args, "Headers", "get", 1); err != nil {
		return Undef(), err
	}
	id, err := thisHeaders(vm, this, "get")
	if err != nil {
		return Undef(), err
	}
	k, err := strArg(vm, args, 0)
	if err != nil {
		return Undef(), err
	}
	n, err := headerName(vm, k)
	if err != nil {
		return Undef(), err
	}

	// Collect all matching values and join with ", ".
	var values []string
	for _, entry := range headersMut(vm, id).List {
		if entry.Name == n {
			values = append(values, entry.Value)
		}
	}
	if len(values) == 0 {
		return Null(), nil
	}
	return StrVal(strings.Join(values, ", ")), nil
}

func headersGetSetCookie(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	id, err := thisHeaders(vm, this, "getSetCookie")
	if err != nil {
		return Undef(), err
	}
	var items []Value
	for _, entry := range headersMut(vm, id).List {
		if entry.Name == "set-cookie" {
			items = append(items, StrVal(entry.Value))
		}
	}
	return vm.NewArray(items), nil
}

func headersHas(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	if err := requiresArgs(vm, args, "Headers", "has", 1); err != nil {
		return Undef(), err
	}
	id, err := thisHeaders(vm, this, "has")
	if err != nil {
		return Undef(), err
	}
	k, err := strArg(vm, args, 0)
	if err != nil {
		return Undef(), err
	}
	n, err := headerName(vm, k)
	if err != nil {
		return Undef(), err
	}
	for _, entry := range headersMut(vm, id).List {
		if entry.Name == n {
			return BoolVal(true), nil
		}
	}
	return BoolVal(false), nil
}

func headersSet(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	// Validate arguments and replace the first match while dropping later duplicates.
	if err := requiresArgs(vm, args, "Headers", "set", 2); err != nil {
		return Undef(), err
	}
	id, err := thisHeaders(vm, this, "set")
	if err != nil {
		return Undef(), err
	}
	k, err := strArg(vm, args, 0)
	if err != nil {
		return Undef(), err
	}
	v, err := strArg(vm, args, 1)
	if err != nil {
		return Undef(), err
	}
	n, err := headerName(vm, k)
	if err != nil {
		return Undef(), err
	}
	nv, err := headerValue(vm, k, v)
	if err != nil {
		return Undef(), err
	}
	h := headersMut(vm, id)
	h.List = setPair(h.List, n, nv)
	return Undef(), nil
}

func headersForEach(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	if err := requiresArgs(vm, args, "Headers", "forEach", 1); err != nil {
		return Undef(), err
	}
	id, err := thisHeaders(vm, this, "forEach")
	if err != nil {
		return Undef(), err
	}
	pairs := HeaderEntries(headersMut(vm, id).List)
	return pairsForEach(vm, this, args, pairs, "Headers.forEach")
}

func headersIter(vm *VM, this Value, name string, kind IterKind) (Value, error) {
	id, err := thisHeaders(vm, this, name)
	if err != nil {
		return Undef(), err
	}
	return exoticIter(vm, id, kind), nil
}

func headersKeys(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	return headersIter(vm, this, "keys", IterKeys)
}

func headersValues(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	return headersIter(vm, this, "values", IterValues)
}

func headersEntries(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	return headersIter(vm, this, "entries", IterEntries)
}

// HeadersObject builds a plain object mapping each canonical header name to its value.
func HeadersObject(vm *VM, id ObjID) Value {
	// Populate a new plain object with canonical header entries.
	objID := vm.NewObject()
	o := vm.Obj(id)
	if o == nil || o.Kind != KindHeaders || o.Headers == nil {
		return ObjVal(objID)
	}
	entries := HeaderEntries(o.Headers.List)
	for _, p := range entries {
		vm.Define(objID, vm.Intern(p.Name), StrVal(p.Value))
	}
	return ObjVal(objID)
}

// HeadersInspect formats a Headers object as Headers {"k":"v",...} with last-write-wins for duplicates.
func HeadersInspect(vm *VM, id ObjID) string {
	o := vm.Obj(id)
	if o == nil || o.Kind != KindHeaders || o.Headers == nil {
		return ""
	}

	// Deduplicate keys in insertion order (last value wins, e.g. for multiple set-cookie headers).
	entries := HeaderEntries(o.Headers.List)
	indexByKey := make(map[string]int, len(entries))
	deduped := make([]Pair, 0, len(entries))
	for _, p := range entries {
		if idx, ok := indexByKey[p.Name]; ok {
			deduped[idx].Value = p.Value
		} else {
			indexByKey[p.Name] = len(deduped)
			deduped = append(deduped, p)
		}
	}

	// Render as Headers {"name":"value",...}.
	var b strings.Builder
	b.WriteString("Headers {")
	for i, p := range deduped {
		if i > 0 {
			b.WriteByte(',')
		}
		convert.Quote(&b, p.Name)
		b.WriteByte(':')
		convert.Quote(&b, p.Value)
	}
	b.WriteByte('}')
	return b.String()
}
