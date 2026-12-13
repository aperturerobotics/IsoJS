package convert

import (
	"math"
	"strconv"
	stdstrings "strings"

	pstr "github.com/aperturerobotics/isojs/strings"
	rt "github.com/aperturerobotics/isojs/vmrt"
)

type jsonParser struct {
	text      string
	i         int
	depth     int
	snapshots bool
	snapshot  rt.Value
}

// Parse parses JSON text into a VM Value.
func Parse(vm *rt.VM, text string) (rt.Value, *rt.Value) {
	v, _, thrown := parseWith(vm, text, false)
	return v, thrown
}

// ParseRevivable parses JSON text and records per-node reviver snapshots:
// [sourceText, primitive] for scalars, or [container, childrenByKey] for objects/arrays.
func ParseRevivable(vm *rt.VM, text string) (rt.Value, rt.Value, *rt.Value) {
	return parseWith(vm, text, true)
}

func parseWith(vm *rt.VM, text string, snapshots bool) (rt.Value, rt.Value, *rt.Value) {
	// Parse one JSON value surrounded by optional JSON whitespace.
	p := jsonParser{
		text:      text,
		snapshots: snapshots,
		snapshot:  rt.Undef(),
	}
	p.ws()
	v, thrown := p.value(vm)
	if thrown != nil {
		return rt.Undef(), rt.Undef(), thrown
	}
	p.ws()
	if p.i < len(p.text) {
		err := p.syntaxError(vm)
		return rt.Undef(), rt.Undef(), &err
	}
	return v, p.snapshot, nil
}

func (p *jsonParser) ws() {
	for p.i < len(p.text) {
		switch p.text[p.i] {
		case ' ', '\t', '\r', '\n':
			p.i++
		default:
			return
		}
	}
}

func (p *jsonParser) syntaxError(vm *rt.VM) rt.Value {
	return vm.SyntaxError("Unexpected token in JSON")
}

func (p *jsonParser) value(vm *rt.VM) (rt.Value, *rt.Value) {
	// Record raw source text for scalar reviver snapshots when enabled.
	if !p.snapshots {
		return p.token(vm)
	}
	start := p.i
	v, thrown := p.token(vm)
	if thrown != nil {
		return rt.Undef(), thrown
	}
	if v.Tag != rt.ValObj {
		src := vm.StringVal(p.text[start:p.i])
		p.snapshot = vm.NewArray([]rt.Value{src, v})
	}
	return v, nil
}

func (p *jsonParser) children(vm *rt.VM) (rt.ID, bool) {
	if !p.snapshots {
		return 0, false
	}
	return vm.Alloc(rt.Obj{Kind: rt.KindOrdinary}), true
}

func (p *jsonParser) snapshotOf(vm *rt.VM, v rt.Value, children rt.ID, hasChildren bool) rt.Value {
	if hasChildren {
		p.snapshot = vm.NewArray([]rt.Value{v, rt.ObjVal(children)})
	}
	return v
}

func (p *jsonParser) token(vm *rt.VM) (rt.Value, *rt.Value) {
	if p.i >= len(p.text) {
		err := p.syntaxError(vm)
		return rt.Undef(), &err
	}
	switch p.text[p.i] {
	case '{':
		return p.object(vm)
	case '[':
		return p.array(vm)
	default:
		return p.scalar(vm, p.text[p.i])
	}
}

func (p *jsonParser) object(vm *rt.VM) (rt.Value, *rt.Value) {
	// Enforce JSON nesting limit and parse comma-separated "key": value entries.
	p.depth++
	if p.depth > maxJSONDepth || vm.StackSpent() {
		err := vm.RangeError("Maximum call stack size exceeded")
		return rt.Undef(), &err
	}
	p.i++
	id := vm.NewObject()
	children, hasChildren := p.children(vm)
	p.ws()
	if p.i < len(p.text) && p.text[p.i] == '}' {
		p.i++
		p.depth--
		return p.snapshotOf(vm, rt.ObjVal(id), children, hasChildren), nil
	}

	// Parse each quoted key, its colon and its value until the closing brace.
	for {
		p.ws()
		if p.i >= len(p.text) || p.text[p.i] != '"' {
			err := p.syntaxError(vm)
			return rt.Undef(), &err
		}
		k, thrown := p.parseString(vm)
		if thrown != nil {
			return rt.Undef(), thrown
		}
		p.ws()
		if p.i >= len(p.text) || p.text[p.i] != ':' {
			err := p.syntaxError(vm)
			return rt.Undef(), &err
		}
		p.i++
		p.ws()
		v, thrown := p.value(vm)
		if thrown != nil {
			return rt.Undef(), thrown
		}
		a := vm.Atoms.Intern(k)
		vm.Define(id, a, v)
		if hasChildren {
			vm.Define(children, a, p.snapshot)
		}
		p.ws()
		if p.i >= len(p.text) {
			err := p.syntaxError(vm)
			return rt.Undef(), &err
		}
		switch p.text[p.i] {
		case ',':
			p.i++
		case '}':
			p.i++
			p.depth--
			return p.snapshotOf(vm, rt.ObjVal(id), children, hasChildren), nil
		default:
			err := p.syntaxError(vm)
			return rt.Undef(), &err
		}
	}
}

func (p *jsonParser) array(vm *rt.VM) (rt.Value, *rt.Value) {
	// Enforce JSON nesting limit and parse comma-separated array elements.
	p.depth++
	if p.depth > maxJSONDepth || vm.StackSpent() {
		err := vm.RangeError("Maximum call stack size exceeded")
		return rt.Undef(), &err
	}
	p.i++
	var items []rt.Value
	children, hasChildren := p.children(vm)
	p.ws()
	if p.i < len(p.text) && p.text[p.i] == ']' {
		p.i++
		p.depth--
		return p.snapshotOf(vm, vm.NewArray(items), children, hasChildren), nil
	}

	// Parse each element and any trailing comma until the closing bracket.
	for {
		p.ws()
		v, thrown := p.value(vm)
		if thrown != nil {
			return rt.Undef(), thrown
		}
		items = append(items, v)
		if hasChildren {
			a := vm.Atoms.Intern(strconv.Itoa(len(items) - 1))
			vm.Define(children, a, p.snapshot)
		}
		p.ws()
		if p.i >= len(p.text) {
			err := p.syntaxError(vm)
			return rt.Undef(), &err
		}
		switch p.text[p.i] {
		case ',':
			p.i++
		case ']':
			p.i++
			p.depth--
			return p.snapshotOf(vm, vm.NewArray(items), children, hasChildren), nil
		default:
			err := p.syntaxError(vm)
			return rt.Undef(), &err
		}
	}
}

func (p *jsonParser) scalar(vm *rt.VM, c byte) (rt.Value, *rt.Value) {
	// Parse string, boolean, null, or strict RFC 8259 JSON number.
	switch {
	case c == '"':
		s, thrown := p.parseString(vm)
		if thrown != nil {
			return rt.Undef(), thrown
		}
		return vm.StringOfStr(s), nil
	case c == 't' && stdstrings.HasPrefix(p.text[p.i:], "true"):
		p.i += 4
		return rt.BoolVal(true), nil
	case c == 'f' && stdstrings.HasPrefix(p.text[p.i:], "false"):
		p.i += 5
		return rt.BoolVal(false), nil
	case c == 'n' && stdstrings.HasPrefix(p.text[p.i:], "null"):
		p.i += 4
		return rt.Null(), nil
	case c == '-' || (c >= '0' && c <= '9'):
		return p.parseNumber(vm)
	default:
		err := p.syntaxError(vm)
		return rt.Undef(), &err
	}
}

func (p *jsonParser) parseNumber(vm *rt.VM) (rt.Value, *rt.Value) {
	// Validate strict JSON number grammar before calling strconv.ParseFloat.
	start := p.i
	if p.text[p.i] == '-' {
		p.i++
	}
	intStart := p.i
	for p.i < len(p.text) && p.text[p.i] >= '0' && p.text[p.i] <= '9' {
		p.i++
	}
	if p.i == intStart || (p.text[intStart] == '0' && p.i-intStart > 1) {
		err := p.syntaxError(vm)
		return rt.Undef(), &err
	}
	if p.i < len(p.text) && p.text[p.i] == '.' {
		p.i++
		fracStart := p.i
		for p.i < len(p.text) && p.text[p.i] >= '0' && p.text[p.i] <= '9' {
			p.i++
		}
		if p.i == fracStart {
			err := p.syntaxError(vm)
			return rt.Undef(), &err
		}
	}
	if p.i < len(p.text) && (p.text[p.i] == 'e' || p.text[p.i] == 'E') {
		p.i++
		if p.i < len(p.text) && (p.text[p.i] == '+' || p.text[p.i] == '-') {
			p.i++
		}
		expStart := p.i
		for p.i < len(p.text) && p.text[p.i] >= '0' && p.text[p.i] <= '9' {
			p.i++
		}
		if p.i == expStart {
			err := p.syntaxError(vm)
			return rt.Undef(), &err
		}
	}

	// Parse the validated number, treating overflow as infinity.
	n, err := strconv.ParseFloat(p.text[start:p.i], 64)
	if err != nil {
		if nErr, ok := err.(*strconv.NumError); ok && nErr.Err == strconv.ErrRange {
			// Overflow to +/-Infinity matches JSON.parse IEEE-754 semantics.
			return rt.NumVal(n), nil
		}
		n = math.NaN()
	}
	return rt.NumVal(n), nil
}

func (p *jsonParser) parseString(vm *rt.VM) (string, *rt.Value) {
	// Zero-copy slice when no escapes are encountered; decode escapes otherwise.
	p.i++
	var out stdstrings.Builder
	escaped := false
	start := p.i
	for {
		if p.i >= len(p.text) {
			err := p.syntaxError(vm)
			return "", &err
		}
		c := p.text[p.i]
		switch {
		case c == '"':
			rest := p.text[start:p.i]
			p.i++
			if !escaped {
				return rest, nil
			}
			out.WriteString(rest)
			return out.String(), nil

		case c == '\\':
			escaped = true
			out.WriteString(p.text[start:p.i])
			p.i++
			if p.i >= len(p.text) {
				err := p.syntaxError(vm)
				return "", &err
			}
			e := p.text[p.i]
			p.i++
			switch e {
			case '"':
				out.WriteByte('"')
			case '\\':
				out.WriteByte('\\')
			case '/':
				out.WriteByte('/')
			case 'b':
				out.WriteByte('\b')
			case 'f':
				out.WriteByte('\f')
			case 'n':
				out.WriteByte('\n')
			case 'r':
				out.WriteByte('\r')
			case 't':
				out.WriteByte('\t')
			case 'u':
				u, thrown := p.hex4(vm)
				if thrown != nil {
					return "", thrown
				}
				units := []uint16{u}
				for units[len(units)-1] >= 0xD800 && units[len(units)-1] < 0xDC00 &&
					p.i+1 < len(p.text) && p.text[p.i] == '\\' && p.text[p.i+1] == 'u' {
					p.i += 2
					next, thrown := p.hex4(vm)
					if thrown != nil {
						return "", thrown
					}
					units = append(units, next)
				}
				out.WriteString(pstr.FromUnits(units))
			default:
				p.i--
				err := p.syntaxError(vm)
				return "", &err
			}
			start = p.i

		case c < 0x20:
			err := p.syntaxError(vm)
			return "", &err

		default:
			p.i++
		}
	}
}

func (p *jsonParser) hex4(vm *rt.VM) (uint16, *rt.Value) {
	// Parse exactly four ASCII hexadecimal digits without allocating on error.
	if p.i+4 > len(p.text) {
		err := p.syntaxError(vm)
		return 0, &err
	}
	var v uint16
	for k := 0; k < 4; k++ {
		c := p.text[p.i+k]
		var d uint16
		switch {
		case c >= '0' && c <= '9':
			d = uint16(c - '0')
		case c >= 'a' && c <= 'f':
			d = uint16(c - 'a' + 10)
		case c >= 'A' && c <= 'F':
			d = uint16(c - 'A' + 10)
		default:
			syn := p.syntaxError(vm)
			return 0, &syn
		}
		v = (v << 4) | d
	}
	p.i += 4
	return v, nil
}
