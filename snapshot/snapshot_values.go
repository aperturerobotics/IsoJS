package snapshot

import (
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// flatMetadataDepth is the maximum container nesting depth serialized as plain JSON
// before switching to the flat iterative wire format.
const flatMetadataDepth = 64

// encodeNum encodes an f64 for JSON, preserving NaN, +Inf, -Inf, and -0.
func encodeNum(n float64) any {
	// Encode special IEEE-754 floats as tagged strings because JSON rejects them.
	if math.IsNaN(n) {
		return "NaN"
	}
	if math.IsInf(n, 1) {
		return "Inf"
	}
	if math.IsInf(n, -1) {
		return "-Inf"
	}
	if n == 0 && math.Signbit(n) {
		return "-0"
	}
	return n
}

// decodeNum decodes an f64 encoded by encodeNum.
func decodeNum(j any) (float64, error) {
	switch v := j.(type) {
	case float64:
		return v, nil
	case string:
		switch v {
		case "NaN":
			return math.NaN(), nil
		case "Inf":
			return math.Inf(1), nil
		case "-Inf":
			return math.Inf(-1), nil
		case "-0":
			return math.Copysign(0, -1), nil
		}
	}
	return 0, invalidSnapshot("expected a number.")
}

// encodeVal encodes a VM Value into its compact JSON representation.
func encodeVal(v Value) any {
	switch v.Kind {
	case ValUndef:
		return "u"
	case ValNull:
		return nil
	case ValBool:
		return v.Bool
	case ValNum:
		return encodeNum(v.Num)
	case ValStr:
		return fmt.Sprintf("s%d", v.U32)
	case ValObj:
		return fmt.Sprintf("o%d", v.U32)
	case ValSym:
		return fmt.Sprintf("y%d", v.U32)
	case ValBig:
		return fmt.Sprintf("b%d", v.U32)
	case ValUninit:
		return "i"
	default:
		return "u"
	}
}

// decodeVal decodes a VM Value from its compact JSON representation.
func decodeVal(j any) (Value, error) {
	// Dispatch on JSON primitive type: null, bool, number, or tagged string.
	switch v := j.(type) {
	case nil:
		return NullValue(), nil
	case bool:
		return BoolValue(v), nil
	case float64:
		return NumValue(v), nil
	case string:
		switch v {
		case "u":
			return UndefValue(), nil
		case "i":
			return UninitValue(), nil
		case "NaN":
			return NumValue(math.NaN()), nil
		case "Inf":
			return NumValue(math.Inf(1)), nil
		case "-Inf":
			return NumValue(math.Inf(-1)), nil
		case "-0":
			return NumValue(math.Copysign(0, -1)), nil
		}
		if len(v) < 2 {
			return Value{}, invalidSnapshot("malformed value tag.")
		}
		id, err := strconv.ParseUint(v[1:], 10, 32)
		if err != nil {
			return Value{}, invalidSnapshot("malformed value id.")
		}
		switch v[0] {
		case 's':
			return StrValue(StrID(id)), nil
		case 'o':
			return ObjValue(ID(id)), nil
		case 'y':
			return SymValue(Atom(id)), nil
		case 'b':
			return BigValue(uint32(id)), nil
		}
	}
	return Value{}, invalidSnapshot("invalid value.")
}

func encodeVals(items []Value) []any {
	out := make([]any, len(items))
	for i, v := range items {
		out[i] = encodeVal(v)
	}
	return out
}

func decodeVals(j any) ([]Value, error) {
	// Validate array input and decode each Value element.
	arr, err := asSlice(j)
	if err != nil {
		return nil, err
	}
	out := make([]Value, len(arr))
	for i, item := range arr {
		v, err := decodeVal(item)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func encodeHostString(s HostString) any {
	// Emit plain UTF-8 strings directly and tag raw UTF-16 code units.
	if len(s.UTF16) == 0 {
		return s.UTF8
	}
	units := make([]any, len(s.UTF16))
	for i, u := range s.UTF16 {
		units[i] = float64(u)
	}
	return []any{"utf16", units}
}

func decodeHostString(j any) (HostString, error) {
	// Accept either a plain UTF-8 string or a tagged ["utf16", [...]] array.
	if s, ok := j.(string); ok {
		return NewHostString(s), nil
	}
	arr, ok := j.([]any)
	if !ok || len(arr) != 2 {
		return HostString{}, invalidSnapshot("a host string is malformed.")
	}
	tag, _ := arr[0].(string)
	if tag != "utf16" {
		return HostString{}, invalidSnapshot("a host string tag is invalid.")
	}
	rawUnits, ok := arr[1].([]any)
	if !ok {
		return HostString{}, invalidSnapshot("a utf16 string is malformed.")
	}

	// Convert each JSON number into a validated uint16 code unit.
	units := make([]uint16, len(rawUnits))
	for i, item := range rawUnits {
		n, err := asUint64(item)
		if err != nil || n > math.MaxUint16 {
			return HostString{}, invalidSnapshot("a utf16 code unit is out of range.")
		}
		units[i] = uint16(n)
	}
	return NewHostStringUTF16(units), nil
}

func encodeHostStrings(list []HostString) []any {
	out := make([]any, len(list))
	for i, s := range list {
		out[i] = encodeHostString(s)
	}
	return out
}

func decodeHostStrings(j any) ([]HostString, error) {
	// Decode a JSON array of HostStrings.
	arr, err := asSlice(j)
	if err != nil {
		return nil, err
	}
	out := make([]HostString, len(arr))
	for i, item := range arr {
		s, err := decodeHostString(item)
		if err != nil {
			return nil, err
		}
		out[i] = s
	}
	return out, nil
}

// nestedPast reports whether d has non-empty containers nested deeper than maxDepth,
// using an explicit stack to handle arbitrarily deep structures safely.
func nestedPast(d *Data, maxDepth int) bool {
	type frame struct {
		node  *Data
		depth int
	}
	// Iteratively inspect container nesting up to maxDepth.
	stack := []frame{{node: d, depth: 0}}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch cur.node.Kind {
		case DataArray:
			if len(cur.node.Array) == 0 {
				continue
			}
			if cur.depth >= maxDepth {
				return true
			}
			for i := range cur.node.Array {
				stack = append(stack, frame{node: &cur.node.Array[i], depth: cur.depth + 1})
			}
		case DataObject:
			if len(cur.node.Object) == 0 {
				continue
			}
			if cur.depth >= maxDepth {
				return true
			}
			for i := range cur.node.Object {
				stack = append(stack, frame{node: &cur.node.Object[i].Val, depth: cur.depth + 1})
			}
		}
	}
	return false
}

// wellFormed reports whether all strings and object keys in d are well-formed UTF-8.
func wellFormed(d *Data) bool {
	// Iteratively check all strings and object keys without recursing.
	stack := []*Data{d}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch cur.Kind {
		case DataString:
			if !cur.Str.IsWellFormed() {
				return false
			}
		case DataArray:
			for i := range cur.Array {
				stack = append(stack, &cur.Array[i])
			}
		case DataObject:
			for i := range cur.Object {
				if !cur.Object[i].Key.IsWellFormed() {
					return false
				}
				stack = append(stack, &cur.Object[i].Val)
			}
		}
	}
	return true
}

// encodeData serializes Data of arbitrary depth into the flat ["hv", ...] stream without recursing.
func encodeData(root *Data) []any {
	// A step is either a node to encode or a key to emit, so the walk can use an explicit stack.
	type step struct {
		isKey bool
		key   HostString
		data  *Data
	}

	// Emit flat prefix-order nodes using an explicit stack.
	nodes := []any{"hv"}
	stack := []step{{data: root}}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur.isKey {
			nodes = append(nodes, encodeHostString(cur.key))
			continue
		}
		switch cur.data.Kind {
		case DataArray:
			nodes = append(nodes, []any{"a", float64(len(cur.data.Array))})
			for i := len(cur.data.Array) - 1; i >= 0; i-- {
				stack = append(stack, step{data: &cur.data.Array[i]})
			}
		case DataObject:
			nodes = append(nodes, []any{"o", float64(len(cur.data.Object))})
			for i := len(cur.data.Object) - 1; i >= 0; i-- {
				stack = append(stack, step{data: &cur.data.Object[i].Val})
				stack = append(stack, step{isKey: true, key: cur.data.Object[i].Key})
			}
		default:
			hv := cur.data.ToHost()
			nodes = append(nodes, encodeHostScalar(&hv))
		}
	}
	return nodes
}

// decodeData reconstructs Data of arbitrary depth from the flat ["hv", ...] stream without recursing.
func decodeData(j any) (Data, error) {
	// openKind names the container being filled by the iterative decoder.
	type openKind uint8
	const (
		openArr openKind = iota
		openObj
	)
	type openFrame struct {
		kind   openKind
		items  []Data
		fields []DataField
		hasKey bool
		key    HostString
		left   int
	}

	// Verify the ["hv", ...] envelope.
	arr, ok := j.([]any)
	if !ok || len(arr) < 2 {
		return Data{}, invalidSnapshot("a host value is malformed.")
	}
	if tag, _ := arr[0].(string); tag != "hv" {
		return Data{}, invalidSnapshot("a host value is malformed.")
	}

	// Consume nodes iteratively, maintaining a stack of open containers.
	var open []openFrame
	idx := 1
	for {
		if idx >= len(arr) {
			return Data{}, invalidSnapshot("a host value is malformed.")
		}
		node := arr[idx]
		idx++

		if len(open) > 0 && open[len(open)-1].kind == openObj && !open[len(open)-1].hasKey {
			k, err := decodeHostString(node)
			if err != nil {
				return Data{}, err
			}
			open[len(open)-1].key = k
			open[len(open)-1].hasKey = true
			continue
		}

		var done Data
		if nodeArr, isArr := node.([]any); isArr && len(nodeArr) > 0 {
			if tag, ok := nodeArr[0].(string); ok && (tag == "a" || tag == "o") {
				if len(nodeArr) < 2 {
					return Data{}, invalidSnapshot("a host value is malformed.")
				}
				n, err := asUint64(nodeArr[1])
				if err != nil {
					return Data{}, err
				}
				if n == 0 {
					if tag == "a" {
						done = Data{Kind: DataArray}
					} else {
						done = Data{Kind: DataObject}
					}
				} else {
					rem := uint64(len(arr) - idx)
					if (tag == "a" && n > rem) || (tag == "o" && n > rem/2) {
						return Data{}, invalidSnapshot("a host value is malformed.")
					}
					if tag == "a" {
						open = append(open, openFrame{kind: openArr, items: make([]Data, 0, n), left: int(n)})
					} else {
						open = append(open, openFrame{kind: openObj, fields: make([]DataField, 0, n), left: int(n)})
					}
					continue
				}
			} else if ok && (tag == "m" || tag == "set" || tag == "e" || tag == "hole") {
				return Data{}, invalidSnapshot("a host value is malformed.")
			} else {
				hv, err := decodeHostScalar(node)
				if err != nil {
					return Data{}, err
				}
				done = DataFromHost(hv)
			}
		} else {
			hv, err := decodeHostScalar(node)
			if err != nil {
				return Data{}, err
			}
			done = DataFromHost(hv)
		}

		// Close completed containers iteratively until the next sibling or root completion.
		for {
			if len(open) == 0 {
				if idx != len(arr) {
					return Data{}, invalidSnapshot("a host value is malformed.")
				}
				return done, nil
			}
			top := &open[len(open)-1]
			if top.kind == openArr {
				top.items = append(top.items, done)
			} else {
				if !top.hasKey {
					return Data{}, invalidSnapshot("a host value is malformed.")
				}
				top.fields = append(top.fields, DataField{Key: top.key, Val: done})
				top.hasKey = false
			}
			top.left--
			if top.left > 0 {
				break
			}
			closed := open[len(open)-1]
			open = open[:len(open)-1]
			if closed.kind == openArr {
				done = Data{Kind: DataArray, Array: closed.items}
			} else {
				done = Data{Kind: DataObject, Object: closed.fields}
			}
		}
	}
}

// encodeHostValue serializes a HostValue of arbitrary depth into the flat ["hv", ...] wire format.
func encodeHostValue(root *HostValue) []any {
	// A step is a value, an object key or a sparse array hole to emit; the walk keeps an explicit stack.
	type stepKind uint8
	const (
		stepVal stepKind = iota
		stepKey
		stepHole
	)
	type step struct {
		kind stepKind
		val  *HostValue
		key  HostString
	}

	// Emit flat prefix-order nodes iteratively without recursing on the call stack.
	nodes := []any{"hv"}
	stack := []step{{kind: stepVal, val: root}}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch cur.kind {
		case stepKey:
			nodes = append(nodes, encodeHostString(cur.key))
			continue
		case stepHole:
			nodes = append(nodes, []any{"hole"})
			continue
		}

		v := cur.val
		first := len(stack)
		switch v.Kind {
		case HostValArray:
			nodes = append(nodes, []any{"a", float64(len(v.Array))})
			for _, item := range v.Array {
				if item == nil {
					stack = append(stack, step{kind: stepHole})
				} else {
					stack = append(stack, step{kind: stepVal, val: item})
				}
			}
		case HostValObject:
			nodes = append(nodes, []any{"o", float64(len(v.Object))})
			for i := range v.Object {
				stack = append(stack, step{kind: stepKey, key: v.Object[i].Key})
				stack = append(stack, step{kind: stepVal, val: &v.Object[i].Val})
			}
		case HostValMap:
			nodes = append(nodes, []any{"m", float64(len(v.Map))})
			for i := range v.Map {
				stack = append(stack, step{kind: stepVal, val: &v.Map[i].Key})
				stack = append(stack, step{kind: stepVal, val: &v.Map[i].Val})
			}
		case HostValSet:
			nodes = append(nodes, []any{"set", float64(len(v.Set))})
			for i := range v.Set {
				stack = append(stack, step{kind: stepVal, val: &v.Set[i]})
			}
		case HostValError:
			e := v.Err
			if e == nil {
				e = &HostError{}
			}
			nodes = append(nodes, []any{
				"e",
				encodeHostString(e.Name),
				encodeHostString(e.Message),
				e.Cause != nil,
				float64(len(e.Fields)),
			})
			if e.Cause != nil {
				stack = append(stack, step{kind: stepVal, val: e.Cause})
			}
			for i := range e.Fields {
				stack = append(stack, step{kind: stepKey, key: e.Fields[i].Key})
				stack = append(stack, step{kind: stepVal, val: &e.Fields[i].Val})
			}
		default:
			nodes = append(nodes, encodeHostScalar(v))
		}
		// Reverse newly pushed children so they pop in forward order.
		for l, r := first, len(stack)-1; l < r; l, r = l+1, r-1 {
			stack[l], stack[r] = stack[r], stack[l]
		}
	}
	return nodes
}

func encodeHostScalar(v *HostValue) any {
	switch v.Kind {
	case HostValUndefined, HostValInterrupt:
		return []any{"u"}
	case HostValNull:
		return nil
	case HostValBool:
		return v.Bool
	case HostValNumber:
		return []any{"n", encodeNum(v.Num)}
	case HostValString:
		return encodeHostString(v.Str)
	case HostValFunction:
		name := ""
		var length uint32
		if v.Fn != nil {
			name = v.Fn.Name
			length = v.Fn.Length
		}
		return []any{"f", name, float64(length)}
	case HostValDurable, HostValNamespace:
		return []any{"f", "", float64(0)}
	case HostValFunctionMarker:
		return []any{"fm"}
	case HostValFailure:
		f := v.Failure
		if f == nil {
			f = &HostFailure{}
		}
		return []any{"fail", f.Kind, encodeHostString(f.Message), encodeHostStrings(f.Suggestions)}
	case HostValLocated:
		e := v.Err
		if e == nil {
			e = &HostError{}
		}
		return []any{"loc", encodeHostString(e.Name), encodeHostString(e.Message)}
	case HostValDate:
		return []any{"date", encodeNum(v.Num)}
	case HostValRegExp:
		return []any{"re", encodeHostString(v.RegExpSource), v.RegExpFlags}
	case HostValURL:
		return []any{"url", v.URLHref}
	case HostValSearchParams:
		return []any{"sp", encodePairs(v.Pairs)}
	case HostValHeaders:
		return []any{"hd", encodePairs(v.Pairs)}
	case HostValBytes:
		return []any{"u8", hex.EncodeToString(v.Bytes)}
	case HostValBuffer:
		return []any{"buf", hex.EncodeToString(v.Bytes)}
	case HostValTypedArray:
		var code uint8
		var raw []byte
		if v.TypedArr != nil {
			code = v.TypedArr.Kind.Code()
			raw = v.TypedArr.ToBytes()
		}
		return []any{"ta", float64(code), hex.EncodeToString(raw)}
	case HostValResponse:
		return []any{"resp"}
	default:
		return nil
	}
}

func decodeHostScalar(j any) (HostValue, error) {
	// Handle plain JSON primitives first (null, bool, string).
	switch v := j.(type) {
	case nil:
		return HostNull(), nil
	case bool:
		return HostBool(v), nil
	case string:
		return HostStringVal(v), nil
	}

	// Split the scalar into its tag and payload.
	arr, ok := j.([]any)
	if !ok || len(arr) == 0 {
		return HostValue{}, invalidSnapshot("a host scalar is malformed.")
	}
	tag, ok := arr[0].(string)
	if !ok {
		return HostValue{}, invalidSnapshot("a host scalar tag is invalid.")
	}

	// Reject tagged nodes missing their required operands before indexing into them.
	switch tag {
	case "f":
		if len(arr) < 3 {
			return HostValue{}, invalidSnapshot("malformed function node.")
		}
	case "date", "url", "sp", "hd", "u8", "buf":
		if len(arr) < 2 {
			return HostValue{}, invalidSnapshot("malformed host scalar node.")
		}
	}

	// Dispatch tagged scalar representations.
	switch tag {
	case "utf16":
		s, err := decodeHostString(j)
		if err != nil {
			return HostValue{}, err
		}
		return HostValue{Kind: HostValString, Str: s}, nil
	case "u":
		return HostUndefined(), nil
	case "n":
		if len(arr) < 2 {
			return HostValue{}, invalidSnapshot("missing number value.")
		}
		n, err := decodeNum(arr[1])
		if err != nil {
			return HostValue{}, err
		}
		return HostNumber(n), nil
	case "f":
		name, _ := arr[1].(string)
		length, _ := asUint64(arr[2])
		return HostValue{Kind: HostValFunction, Fn: &HostFunction{Name: name, Length: uint32(length)}}, nil
	case "fm":
		return HostValue{Kind: HostValFunctionMarker}, nil
	case "fail":
		if len(arr) < 4 {
			return HostValue{}, invalidSnapshot("malformed failure node.")
		}
		kind, _ := arr[1].(string)
		msg, err := decodeHostString(arr[2])
		if err != nil {
			return HostValue{}, err
		}
		sugs, err := decodeHostStrings(arr[3])
		if err != nil {
			return HostValue{}, err
		}
		return HostValue{Kind: HostValFailure, Failure: &HostFailure{Kind: kind, Message: msg, Suggestions: sugs}}, nil
	case "loc":
		if len(arr) < 3 {
			return HostValue{}, invalidSnapshot("malformed located error.")
		}
		name, err := decodeHostString(arr[1])
		if err != nil {
			return HostValue{}, err
		}
		msg, err := decodeHostString(arr[2])
		if err != nil {
			return HostValue{}, err
		}
		return HostValue{Kind: HostValLocated, Err: &HostError{Name: name, Message: msg}}, nil
	case "date":
		n, err := decodeNum(arr[1])
		if err != nil {
			return HostValue{}, err
		}
		return HostValue{Kind: HostValDate, Num: n}, nil
	case "re":
		if len(arr) < 3 {
			return HostValue{}, invalidSnapshot("malformed regexp node.")
		}
		src, err := decodeHostString(arr[1])
		if err != nil {
			return HostValue{}, err
		}
		flags, _ := arr[2].(string)
		return HostValue{Kind: HostValRegExp, RegExpSource: src, RegExpFlags: flags}, nil
	case "url":
		href, _ := arr[1].(string)
		return HostValue{Kind: HostValURL, URLHref: href}, nil
	case "sp":
		pairs, err := decodePairs(arr[1])
		if err != nil {
			return HostValue{}, err
		}
		return HostValue{Kind: HostValSearchParams, Pairs: pairs}, nil
	case "hd":
		pairs, err := decodePairs(arr[1])
		if err != nil {
			return HostValue{}, err
		}
		return HostValue{Kind: HostValHeaders, Pairs: pairs}, nil
	case "u8":
		raw, err := decodeHexString(arr[1])
		if err != nil {
			return HostValue{}, err
		}
		return HostValue{Kind: HostValBytes, Bytes: raw}, nil
	case "buf":
		raw, err := decodeHexString(arr[1])
		if err != nil {
			return HostValue{}, err
		}
		return HostValue{Kind: HostValBuffer, Bytes: raw}, nil
	case "ta":
		if len(arr) < 3 {
			return HostValue{}, invalidSnapshot("malformed typed array node.")
		}
		code, err := asUint64(arr[1])
		if err != nil {
			return HostValue{}, err
		}
		raw, err := decodeHexString(arr[2])
		if err != nil {
			return HostValue{}, err
		}
		return HostValue{
			Kind: HostValTypedArray,
			TypedArr: &TypedArray{
				Kind:   TypedArrayKind(code),
				Buf:    NewSharedBytes(raw),
				Length: len(raw),
			},
		}, nil
	case "resp":
		return HostValue{Kind: HostValResponse}, nil
	}
	return HostValue{}, invalidSnapshot("unknown host scalar tag.")
}

// decodeHostValue reconstructs a HostValue from the flat ["hv", ...] wire format without recursing.
func decodeHostValue(j any) (HostValue, error) {
	return decodeHostValueWithin(j, math.MaxInt)
}

// decodeHostValueWithin reconstructs a HostValue while enforcing a maximum container depth.
func decodeHostValueWithin(j any, maxDepth int) (HostValue, error) {
	// openKind names the container being filled by the iterative decoder.
	type openKind uint8
	const (
		openHVArr openKind = iota
		openHVObj
		openHVMap
		openHVSet
		openHVErr
	)
	type openFrame struct {
		kind      openKind
		arr       []*HostValue
		obj       []HostField
		m         []HostMapEntry
		set       []HostValue
		errObj    *HostError
		wantCause bool
		hasKey    bool
		strKey    HostString
		valKey    HostValue
		left      int
	}

	// Validate envelope header ["hv", ...].
	nodes, ok := j.([]any)
	if !ok || len(nodes) < 2 {
		return HostValue{}, invalidSnapshot("a host value is malformed.")
	}
	if tag, _ := nodes[0].(string); tag != "hv" {
		return HostValue{}, invalidSnapshot("a host value is malformed.")
	}

	// Iteratively parse nodes into open container frames.
	var open []openFrame
	idx := 1
	for {
		if idx >= len(nodes) {
			return HostValue{}, invalidSnapshot("a host value is malformed.")
		}
		node := nodes[idx]
		idx++

		if len(open) > 0 {
			top := &open[len(open)-1]
			if (top.kind == openHVObj || (top.kind == openHVErr && !top.wantCause)) && !top.hasKey {
				k, err := decodeHostString(node)
				if err != nil {
					return HostValue{}, err
				}
				top.strKey = k
				top.hasKey = true
				continue
			}
		}

		var done *HostValue
		isHole := false
		if nodeArr, isArr := node.([]any); isArr && len(nodeArr) > 0 {
			tag, _ := nodeArr[0].(string)
			switch tag {
			case "hole":
				isHole = true
			case "a", "o", "m", "set":
				if len(nodeArr) < 2 {
					return HostValue{}, invalidSnapshot("a host value container is malformed.")
				}
				n, err := asUint64(nodeArr[1])
				if err != nil {
					return HostValue{}, err
				}
				if n == 0 {
					switch tag {
					case "a":
						done = &HostValue{Kind: HostValArray}
					case "o":
						done = &HostValue{Kind: HostValObject}
					case "m":
						done = &HostValue{Kind: HostValMap}
					case "set":
						done = &HostValue{Kind: HostValSet}
					}
				} else {
					if len(open) >= maxDepth {
						return HostValue{}, invalidSnapshot("a host value exceeds max depth.")
					}
					rem := uint64(len(nodes) - idx)
					if ((tag == "a" || tag == "set") && n > rem) || ((tag == "o" || tag == "m") && n > rem/2) {
						return HostValue{}, invalidSnapshot("a host value is malformed.")
					}
					switch tag {
					case "a":
						open = append(open, openFrame{kind: openHVArr, arr: make([]*HostValue, 0, n), left: int(n)})
					case "o":
						open = append(open, openFrame{kind: openHVObj, obj: make([]HostField, 0, n), left: int(n)})
					case "m":
						open = append(open, openFrame{kind: openHVMap, m: make([]HostMapEntry, 0, n), left: int(n)})
					case "set":
						open = append(open, openFrame{kind: openHVSet, set: make([]HostValue, 0, n), left: int(n)})
					}
					continue
				}
			case "e":
				if len(nodeArr) < 5 {
					return HostValue{}, invalidSnapshot("a host error node is malformed.")
				}
				name, err := decodeHostString(nodeArr[1])
				if err != nil {
					return HostValue{}, err
				}
				msg, err := decodeHostString(nodeArr[2])
				if err != nil {
					return HostValue{}, err
				}
				hasCause, ok := nodeArr[3].(bool)
				if !ok {
					return HostValue{}, invalidSnapshot("a host error cause flag is invalid.")
				}
				fieldCount, err := asUint64(nodeArr[4])
				if err != nil {
					return HostValue{}, err
				}
				rem := uint64(len(nodes) - idx)
				if fieldCount > rem/2 || (hasCause && 1+fieldCount*2 > rem) {
					return HostValue{}, invalidSnapshot("a host value is malformed.")
				}
				errObj := &HostError{Name: name, Message: msg, Fields: make([]HostField, 0, fieldCount)}
				totalLeft := int(fieldCount)
				if hasCause {
					totalLeft++
				}
				if totalLeft == 0 {
					done = &HostValue{Kind: HostValError, Err: errObj}
				} else {
					if len(open) >= maxDepth {
						return HostValue{}, invalidSnapshot("a host value exceeds max depth.")
					}
					open = append(open, openFrame{
						kind:      openHVErr,
						errObj:    errObj,
						wantCause: hasCause,
						left:      totalLeft,
					})
					continue
				}
			default:
				scalar, err := decodeHostScalar(node)
				if err != nil {
					return HostValue{}, err
				}
				done = &scalar
			}
		} else {
			scalar, err := decodeHostScalar(node)
			if err != nil {
				return HostValue{}, err
			}
			done = &scalar
		}

		// Attach completed value (or hole) to enclosing container(s).
		for {
			if len(open) == 0 {
				if isHole || idx != len(nodes) {
					return HostValue{}, invalidSnapshot("a host value is malformed.")
				}
				return *done, nil
			}
			top := &open[len(open)-1]
			switch top.kind {
			case openHVArr:
				if isHole {
					top.arr = append(top.arr, nil)
				} else {
					vCopy := *done
					top.arr = append(top.arr, &vCopy)
				}
				top.left--
			case openHVObj:
				if isHole || !top.hasKey {
					return HostValue{}, invalidSnapshot("a host value is malformed.")
				}
				top.obj = append(top.obj, HostField{Key: top.strKey, Val: *done})
				top.hasKey = false
				top.left--
			case openHVMap:
				if isHole {
					return HostValue{}, invalidSnapshot("a host value is malformed.")
				}
				if !top.hasKey {
					top.valKey = *done
					top.hasKey = true
					break
				}
				top.m = append(top.m, HostMapEntry{Key: top.valKey, Val: *done})
				top.hasKey = false
				top.left--
			case openHVSet:
				if isHole {
					return HostValue{}, invalidSnapshot("a host value is malformed.")
				}
				top.set = append(top.set, *done)
				top.left--
			case openHVErr:
				if isHole {
					return HostValue{}, invalidSnapshot("a host value is malformed.")
				}
				if top.wantCause {
					vCopy := *done
					top.errObj.Cause = &vCopy
					top.wantCause = false
				} else {
					if !top.hasKey {
						return HostValue{}, invalidSnapshot("a host value is malformed.")
					}
					top.errObj.Fields = append(top.errObj.Fields, HostField{Key: top.strKey, Val: *done})
					top.hasKey = false
				}
				top.left--
			}
			isHole = false
			if top.left > 0 {
				break
			}
			closed := open[len(open)-1]
			open = open[:len(open)-1]
			switch closed.kind {
			case openHVArr:
				done = &HostValue{Kind: HostValArray, Array: closed.arr}
			case openHVObj:
				done = &HostValue{Kind: HostValObject, Object: closed.obj}
			case openHVMap:
				done = &HostValue{Kind: HostValMap, Map: closed.m}
			case openHVSet:
				done = &HostValue{Kind: HostValSet, Set: closed.set}
			case openHVErr:
				done = &HostValue{Kind: HostValError, Err: closed.errObj}
			}
		}
	}
}

func encodePairs(pairs [][2]string) []any {
	out := make([]any, len(pairs))
	for i, p := range pairs {
		out[i] = []any{p[0], p[1]}
	}
	return out
}

func decodePairs(j any) ([][2]string, error) {
	// Decode a JSON array of [string, string] pairs.
	arr, err := asSlice(j)
	if err != nil {
		return nil, err
	}
	out := make([][2]string, len(arr))
	for i, item := range arr {
		pair, err := asSlice(item)
		if err != nil || len(pair) != 2 {
			return nil, invalidSnapshot("expected string pair.")
		}
		k, ok1 := pair[0].(string)
		v, ok2 := pair[1].(string)
		if !ok1 || !ok2 {
			return nil, invalidSnapshot("expected string pair elements.")
		}
		out[i] = [2]string{k, v}
	}
	return out, nil
}

func decodeHexString(j any) ([]byte, error) {
	// Take the hex text and decode it.
	s, ok := j.(string)
	if !ok {
		return nil, invalidSnapshot("expected hex string.")
	}
	raw, err := hex.DecodeString(s)
	if err != nil {
		return nil, invalidSnapshot("invalid hex bytes.")
	}
	return raw, nil
}

func asSlice(j any) ([]any, error) {
	arr, ok := j.([]any)
	if !ok {
		return nil, invalidSnapshot("expected JSON array.")
	}
	return arr, nil
}

func asMap(j any) (map[string]any, error) {
	m, ok := j.(map[string]any)
	if !ok {
		return nil, invalidSnapshot("expected JSON object.")
	}
	return m, nil
}

func asUint64(j any) (uint64, error) {
	f, ok := j.(float64)
	if !ok || f < 0 || math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
		return 0, invalidSnapshot("expected unsigned integer.")
	}
	return uint64(f), nil
}

func fieldOf(m map[string]any, name string) (any, error) {
	v, ok := m[name]
	if !ok {
		return nil, invalidSnapshot(fmt.Sprintf("missing field %q.", name))
	}
	return v, nil
}

func formatLogicalOp(op Op) string {
	switch op.Kind {
	case OpGetProp:
		return fmt.Sprintf("GetProp(%d)", op.A)
	case OpSetProp:
		return fmt.Sprintf("SetProp(%d)", op.A)
	case OpGetMethod:
		return fmt.Sprintf("GetMethod(%d)", op.A)
	case OpGetPropLocal:
		// Mask out the upper 16-bit ephemeral IC index.
		return fmt.Sprintf("GetPropLocal(%d,%d)", op.A&0xffff, op.IC&0xffff)
	default:
		return fmt.Sprintf("Op(%d,%d)", op.Kind, op.A)
	}
}

func formatLogicalCode(code []Op) string {
	// Join logical instruction strings without ephemeral IC slot indices.
	var b strings.Builder
	b.WriteByte('[')
	for i, op := range code {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(formatLogicalOp(op))
	}
	b.WriteByte(']')
	return b.String()
}
