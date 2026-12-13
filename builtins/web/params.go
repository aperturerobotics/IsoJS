package web

import (
	"slices"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Params holds the ordered name-value pairs of a URLSearchParams object
// and an optional link back to its owning URL object.
type Params struct {
	List []Pair
	URL  ObjID
}

const hexDigits = "0123456789ABCDEF"

func isFormUnreserved(b byte) bool {
	return (b >= '0' && b <= '9') ||
		(b >= 'A' && b <= 'Z') ||
		(b >= 'a' && b <= 'z') ||
		b == '*' || b == '-' || b == '.' || b == '_'
}

func appendFormEncoded(b *strings.Builder, s string) {
	// Percent-encode according to WHATWG application/x-www-form-urlencoded rules.
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ':
			b.WriteByte('+')
		case isFormUnreserved(c):
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0x0f])
		}
	}
}

func fromHex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

// decodeFormComponent decodes an application/x-www-form-urlencoded name or value: '+' becomes a
// space, valid %XX escapes are decoded, malformed '%' is kept, and invalid UTF-8 is replaced lossily.
func decodeFormComponent(s string) string {
	if !strings.ContainsAny(s, "+%") {
		return toValidUTF8(s, false)
	}
	return toValidUTF8(string(percentDecode(s, true)), false)
}

// Serialize encodes a list of pairs using application/x-www-form-urlencoded format.
func Serialize(list []Pair) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	for i, p := range list {
		if i > 0 {
			b.WriteByte('&')
		}
		appendFormEncoded(&b, p.Name)
		b.WriteByte('=')
		appendFormEncoded(&b, p.Value)
	}
	return b.String()
}

// parseQuery decodes a query string (with optional leading '?') into pairs.
func parseQuery(s string) []Pair {
	s = strings.TrimPrefix(s, "?")
	if s == "" {
		return nil
	}
	parts := strings.Split(s, "&")
	out := make([]Pair, 0, len(parts))
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		name, val, _ := strings.Cut(seg, "=")
		out = append(out, Pair{
			Name:  decodeFormComponent(name),
			Value: decodeFormComponent(val),
		})
	}
	return out
}

// ParamsText returns the serialized query string of a URLSearchParams object.
func ParamsText(vm *VM, id ObjID) string {
	o := vm.Obj(id)
	if o == nil || o.Kind != KindSearchParams || o.Params == nil {
		return ""
	}
	return Serialize(o.Params.List)
}

// ParamsSize returns the number of entries in a URLSearchParams object.
func ParamsSize(vm *VM, id ObjID) int {
	o := vm.Obj(id)
	if o == nil || o.Kind != KindSearchParams || o.Params == nil {
		return 0
	}
	return len(o.Params.List)
}

// NewParams allocates a standalone URLSearchParams object from list.
func NewParams(vm *VM, list []Pair) Value {
	Setup(vm)
	return ObjVal(vm.Alloc(&Obj{
		Proto:  vm.Std.ParamsProto,
		Kind:   KindSearchParams,
		Params: &Params{List: list, URL: 0},
	}))
}

func paramsMut(vm *VM, id ObjID) *Params {
	return vm.Obj(id).Params
}

// updateParams writes a modified URLSearchParams list back into its linked URL, if any.
func updateParams(vm *VM, id ObjID) {
	p := paramsMut(vm, id)
	if p == nil || p.URL == 0 {
		return
	}
	if uo := vm.Obj(p.URL); uo != nil && uo.Kind == KindUrl && uo.Url != nil {
		uo.Url.URL.SetQuery(Serialize(p.List))
	}
}

func paramsCtor(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	if err := requiresNew(vm, this, "URLSearchParams"); err != nil {
		return Undef(), err
	}
	init := arg(args, 0)

	// Dispatch initialization based on the input value kind.
	var list []Pair
	switch init.Kind {
	case ValUndef:
		list = nil
	case ValStr:
		list = parseQuery(sanitizeUSV(init.Str))
	case ValNull, ValNum, ValBool:
		s, err := vm.StringOf(init)
		if err != nil {
			return Undef(), err
		}
		list = parseQuery(s)
	case ValObj:
		if o := vm.Obj(init.Obj); o != nil && o.Kind == KindSearchParams && o.Params != nil {
			list = slices.Clone(o.Params.List)
			break
		}
		var err error
		list, err = readPairs(vm, init, false)
		if err != nil {
			return Undef(), err
		}
	default:
		var err error
		list, err = readPairs(vm, init, false)
		if err != nil {
			return Undef(), err
		}
	}
	return NewParams(vm, list), nil
}

func thisParams(vm *VM, this Value, name string) (ObjID, error) {
	if id, ok := this.AsObj(); ok {
		if o := vm.Obj(id); o != nil && o.Kind == KindSearchParams {
			return id, nil
		}
	}
	return 0, incompatible(vm, "URLSearchParams.prototype."+name, this)
}

func paramsAppend(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	// Validate arguments and append the normalized pair.
	if err := requiresArgs(vm, args, "URLSearchParams", "append", 2); err != nil {
		return Undef(), err
	}
	id, err := thisParams(vm, this, "append")
	if err != nil {
		return Undef(), err
	}
	k, err := usvArg(vm, args, 0)
	if err != nil {
		return Undef(), err
	}
	v, err := usvArg(vm, args, 1)
	if err != nil {
		return Undef(), err
	}
	p := paramsMut(vm, id)
	p.List = append(p.List, Pair{Name: k, Value: v})
	updateParams(vm, id)
	return Undef(), nil
}

func paramsDelete(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	// Validate arguments and filter matching entries in a single pass.
	if err := requiresArgs(vm, args, "URLSearchParams", "delete", 1); err != nil {
		return Undef(), err
	}
	id, err := thisParams(vm, this, "delete")
	if err != nil {
		return Undef(), err
	}
	k, err := usvArg(vm, args, 0)
	if err != nil {
		return Undef(), err
	}
	hasVal := arg(args, 1).Kind != ValUndef
	var targetVal string
	if hasVal {
		targetVal, err = usvArg(vm, args, 1)
		if err != nil {
			return Undef(), err
		}
	}
	p := paramsMut(vm, id)
	kept := p.List[:0]
	for _, entry := range p.List {
		if entry.Name == k && (!hasVal || entry.Value == targetVal) {
			continue
		}
		kept = append(kept, entry)
	}
	p.List = kept
	updateParams(vm, id)
	return Undef(), nil
}

func paramsGet(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	if err := requiresArgs(vm, args, "URLSearchParams", "get", 1); err != nil {
		return Undef(), err
	}
	id, err := thisParams(vm, this, "get")
	if err != nil {
		return Undef(), err
	}
	k, err := usvArg(vm, args, 0)
	if err != nil {
		return Undef(), err
	}
	for _, entry := range paramsMut(vm, id).List {
		if entry.Name == k {
			return StrVal(entry.Value), nil
		}
	}
	return Null(), nil
}

func paramsGetAll(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	if err := requiresArgs(vm, args, "URLSearchParams", "getAll", 1); err != nil {
		return Undef(), err
	}
	id, err := thisParams(vm, this, "getAll")
	if err != nil {
		return Undef(), err
	}
	k, err := usvArg(vm, args, 0)
	if err != nil {
		return Undef(), err
	}
	var items []Value
	for _, entry := range paramsMut(vm, id).List {
		if entry.Name == k {
			items = append(items, StrVal(entry.Value))
		}
	}
	return vm.NewArray(items), nil
}

func paramsHas(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	if err := requiresArgs(vm, args, "URLSearchParams", "has", 1); err != nil {
		return Undef(), err
	}
	id, err := thisParams(vm, this, "has")
	if err != nil {
		return Undef(), err
	}
	k, err := usvArg(vm, args, 0)
	if err != nil {
		return Undef(), err
	}
	hasVal := arg(args, 1).Kind != ValUndef
	var targetVal string
	if hasVal {
		targetVal, err = usvArg(vm, args, 1)
		if err != nil {
			return Undef(), err
		}
	}
	for _, entry := range paramsMut(vm, id).List {
		if entry.Name == k && (!hasVal || entry.Value == targetVal) {
			return BoolVal(true), nil
		}
	}
	return BoolVal(false), nil
}

func paramsSet(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	// Replace the first matching entry and compact out any subsequent duplicates in O(n).
	if err := requiresArgs(vm, args, "URLSearchParams", "set", 2); err != nil {
		return Undef(), err
	}
	id, err := thisParams(vm, this, "set")
	if err != nil {
		return Undef(), err
	}
	k, err := usvArg(vm, args, 0)
	if err != nil {
		return Undef(), err
	}
	v, err := usvArg(vm, args, 1)
	if err != nil {
		return Undef(), err
	}
	p := paramsMut(vm, id)
	p.List = setPair(p.List, k, v)
	updateParams(vm, id)
	return Undef(), nil
}

// setPair replaces the first entry matching key and drops later duplicates in a single pass,
// or appends (key, val) if key is not present.
func setPair(list []Pair, key, val string) []Pair {
	found := false
	out := list[:0]
	for _, entry := range list {
		if entry.Name != key {
			out = append(out, entry)
			continue
		}
		if !found {
			out = append(out, Pair{Name: key, Value: val})
			found = true
		}
	}
	if !found {
		out = append(out, Pair{Name: key, Value: val})
	}
	return out
}

func paramsSort(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	// Stable sort by UTF-16 code unit order per WHATWG URLSearchParams.sort().
	id, err := thisParams(vm, this, "sort")
	if err != nil {
		return Undef(), err
	}
	p := paramsMut(vm, id)
	sort.SliceStable(p.List, func(i, j int) bool {
		return compareUTF16(p.List[i].Name, p.List[j].Name) < 0
	})
	updateParams(vm, id)
	return Undef(), nil
}

// utf16Cursor streams UTF-16 code units from a UTF-8 string without heap allocations.
type utf16Cursor struct {
	s   string
	pos int
	lo  uint16
	has bool
}

func (c *utf16Cursor) next() (uint16, bool) {
	// Return buffered low surrogate before decoding the next UTF-8 rune.
	if c.has {
		c.has = false
		return c.lo, true
	}
	if c.pos >= len(c.s) {
		return 0, false
	}
	if b := c.s[c.pos]; b < utf8.RuneSelf {
		c.pos++
		return uint16(b), true
	}
	r, size := utf8.DecodeRuneInString(c.s[c.pos:])
	c.pos += size
	if r <= 0xFFFF {
		return uint16(r), true
	}
	hi, lo := utf16.EncodeRune(r)
	c.lo = uint16(lo)
	c.has = true
	return uint16(hi), true
}

func compareUTF16(a, b string) int {
	// Fast path for identical strings.
	if a == b {
		return 0
	}
	ca, cb := utf16Cursor{s: a}, utf16Cursor{s: b}
	for {
		ua, oka := ca.next()
		ub, okb := cb.next()
		if !oka || !okb {
			switch {
			case oka:
				return 1
			case okb:
				return -1
			default:
				return 0
			}
		}
		if ua < ub {
			return -1
		}
		if ua > ub {
			return 1
		}
	}
}

func paramsForEach(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	if err := requiresArgs(vm, args, "URLSearchParams", "forEach", 1); err != nil {
		return Undef(), err
	}
	id, err := thisParams(vm, this, "forEach")
	if err != nil {
		return Undef(), err
	}
	pairs := slices.Clone(paramsMut(vm, id).List)
	return pairsForEach(vm, this, args, pairs, "URLSearchParams.forEach")
}

func paramsToString(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	id, err := thisParams(vm, this, "toString")
	if err != nil {
		return Undef(), err
	}
	return StrVal(ParamsText(vm, id)), nil
}

func paramsIter(vm *VM, this Value, name string, kind IterKind) (Value, error) {
	id, err := thisParams(vm, this, name)
	if err != nil {
		return Undef(), err
	}
	return exoticIter(vm, id, kind), nil
}

func paramsKeys(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	return paramsIter(vm, this, "keys", IterKeys)
}

func paramsValues(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	return paramsIter(vm, this, "values", IterValues)
}

func paramsEntries(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	return paramsIter(vm, this, "entries", IterEntries)
}
