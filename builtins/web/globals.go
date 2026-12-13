package web

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

const (
	uuidByteLen     = 16
	uuidVersionMask = 0x0f
	uuidVersion4    = 0x40
	uuidVariantMask = 0x3f
	uuidVariantRFC  = 0x80
)

// SetupGlobals installs the global crypto object and structuredClone function on vm.
func SetupGlobals(vm *VM) {
	// Register crypto object with randomUUID and getRandomValues methods.
	cryptoID := vm.NewObject()
	vm.Std.CryptoObj = cryptoID
	vm.Methods(cryptoID, []struct {
		Name string
		Fn   NativeFunc
	}{
		{"randomUUID", cryptoRandomUUID},
		{"getRandomValues", cryptoGetRandomValues},
	})
	vm.Global("crypto", ObjVal(cryptoID))

	// Register global structuredClone function.
	cloneFn := vm.NativeFn("structuredClone", structuredClone, Undef())
	vm.Global("structuredClone", cloneFn)
}

// randomBytes fills a slice of n bytes from the host provider, OS CSPRNG, or xorshift64 fallback.
func randomBytes(vm *VM, n int) ([]byte, error) {
	buf := make([]byte, n)
	if vm.RandomProvider != nil {
		if err := vm.RandomProvider(buf); err != nil {
			return nil, vm.Error(err.Error())
		}
		return buf, nil
	}

	// Prefer the OS cryptographically secure random source.
	if _, err := rand.Read(buf); err == nil {
		return buf, nil
	}

	// Fall back to deterministic xorshift64 when OS randomness is unavailable.
	for i := range buf {
		x := vm.RNG
		if x == 0 {
			x = defaultRNGSeed
		}
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		vm.RNG = x
		buf[i] = byte(x >> 24)
	}
	return buf, nil
}

func cryptoRandomUUID(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
	// Generate 16 random bytes and set RFC 4122 version 4 and variant bits.
	b, err := randomBytes(vm, uuidByteLen)
	if err != nil {
		return Undef(), err
	}
	b[6] = (b[6] & uuidVersionMask) | uuidVersion4
	b[8] = (b[8] & uuidVariantMask) | uuidVariantRFC

	// Format as canonical 8-4-4-4-12 lowercase hexadecimal UUID string.
	h := hex.EncodeToString(b)
	uuid := fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
	return StrVal(uuid), nil
}

func cryptoGetRandomValues(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	// Require an integer typed array target.
	target := arg(args, 0)
	var view *BytesData
	if id, ok := target.AsObj(); ok {
		if o := vm.Obj(id); o != nil && o.Kind == KindBytes && o.Bytes != nil && o.Bytes.Elem.IsTypedArray() {
			view = o.Bytes
		}
	}
	if view == nil || view.Elem.IsFloat() {
		expected := "a Uint8Array"
		if view != nil {
			expected = "an integer typed array"
		}
		desc := vm.DescribeValue(target)
		return Undef(), vm.TypeError(fmt.Sprintf("crypto.getRandomValues expects %s, received %s.", expected, desc))
	}

	// Fill the target view's active byte range in place and return the target.
	data, err := randomBytes(vm, view.Length)
	if err != nil {
		return Undef(), err
	}
	copy(view.Slice(), data)
	return target, nil
}

func structuredClone(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	if len(args) == 0 {
		return Undef(), vm.TypeError("structuredClone requires 1 argument")
	}
	memo := make(map[ObjID]ObjID)
	return cloneValue(vm, args[0], memo, 0)
}

func cloneError(vm *VM, v Value) error {
	return vm.TypeError(fmt.Sprintf("DataCloneError: %s could not be cloned.", vm.DescribeValue(v)))
}

func cloneValue(vm *VM, v Value, memo map[ObjID]ObjID, depth int) (Value, error) {
	// Primitives copy by value except Symbols, which are rejected.
	if v.Kind == ValSym {
		return Undef(), cloneError(vm, v)
	}
	id, ok := v.AsObj()
	if !ok {
		return v, nil
	}
	if existing, seen := memo[id]; seen {
		return ObjVal(existing), nil
	}

	// Guard against exceeding the configured recursion stack budget.
	maxDepth := vm.MaxCloneDepth
	if maxDepth <= 0 {
		maxDepth = DefaultMaxCloneDepth
	}
	if depth >= maxDepth {
		return Undef(), vm.RangeError("Maximum call stack size exceeded")
	}

	o := vm.Obj(id)
	if o == nil {
		return Undef(), cloneError(vm, v)
	}

	// Dispatch deep cloning according to the object's internal kind.
	switch o.Kind {
	case KindDate:
		copyID := vm.Alloc(&Obj{Proto: vm.Std.DateProto, Kind: KindDate, Date: o.Date})
		memo[id] = copyID
		return ObjVal(copyID), nil
	case KindRegExp:
		return cloneRegExp(vm, id, o.RegExp, memo), nil
	case KindBytes:
		return cloneBytes(vm, id, o.Bytes, memo, depth)
	case KindMap, KindSet:
		return cloneMapOrSet(vm, id, o, memo, depth)
	case KindError:
		return cloneErrorObj(vm, id, memo, depth)
	case KindArray:
		return cloneArray(vm, id, o, memo, depth)
	case KindOrdinary, KindArguments, KindTextDecoder:
		return clonePlainObject(vm, id, memo, depth)
	default:
		return Undef(), cloneError(vm, v)
	}
}

func cloneRegExp(vm *VM, id ObjID, re *RegExpData, memo map[ObjID]ObjID) Value {
	cloned := &RegExpData{}
	if re != nil {
		cloned.Source = re.Source
		cloned.Flags = re.Flags
	}
	copyID := vm.Alloc(&Obj{Proto: vm.Std.RegExpProto, Kind: KindRegExp, RegExp: cloned})
	memo[id] = copyID
	return ObjVal(copyID)
}

func cloneBytes(vm *VM, id ObjID, b *BytesData, memo map[ObjID]ObjID, depth int) (Value, error) {
	if b == nil {
		return Undef(), cloneError(vm, ObjVal(id))
	}

	// DataView clones its backing ArrayBuffer via memo and points at the same slice window.
	if b.Elem == ElemDataView {
		bufID := b.Buffer
		var clonedStore []byte
		var clonedBufID ObjID
		if bufID != 0 {
			bufCopy, err := cloneValue(vm, ObjVal(bufID), memo, depth+1)
			if err != nil {
				return Undef(), err
			}
			clonedBufID = bufCopy.Obj
			if bo := vm.Obj(clonedBufID); bo != nil && bo.Bytes != nil {
				clonedStore = bo.Bytes.Store
			}
		} else {
			clonedStore = append([]byte(nil), b.Store...)
		}
		copyID := vm.Alloc(&Obj{
			Proto: vm.Std.DataViewProto,
			Kind:  KindBytes,
			Bytes: &BytesData{
				Store:  clonedStore,
				Offset: b.Offset,
				Length: b.Length,
				Elem:   ElemDataView,
				Buffer: clonedBufID,
			},
		})
		memo[id] = copyID
		return ObjVal(copyID), nil
	}

	// ArrayBuffer and typed arrays copy their active bytes into a fresh backing buffer.
	raw := append([]byte(nil), b.Slice()...)
	proto := vm.Std.TypedArrayProto
	if b.Elem == ElemArrayBuffer {
		proto = vm.Std.ArrayBufferProto
	}
	copyID := vm.Alloc(&Obj{
		Proto: proto,
		Kind:  KindBytes,
		Bytes: &BytesData{
			Store:  raw,
			Offset: 0,
			Length: len(raw),
			Elem:   b.Elem,
		},
	})
	memo[id] = copyID
	return ObjVal(copyID), nil
}

func cloneMapOrSet(vm *VM, id ObjID, o *Obj, memo map[ObjID]ObjID, depth int) (Value, error) {
	// Allocate target Map or Set before recursing so self-references resolve via memo.
	proto := vm.Std.MapProto
	if o.Kind == KindSet {
		proto = vm.Std.SetProto
	}
	copyID := vm.Alloc(&Obj{Proto: proto, Kind: o.Kind, Map: &MapData{}})
	memo[id] = copyID

	if o.Map == nil {
		return ObjVal(copyID), nil
	}
	dst := vm.Obj(copyID).Map
	for _, entry := range o.Map.Entries {
		k, err := cloneValue(vm, entry.Key, memo, depth+1)
		if err != nil {
			return Undef(), err
		}
		v, err := cloneValue(vm, entry.Value, memo, depth+1)
		if err != nil {
			return Undef(), err
		}
		dst.Set(k, v)
	}
	return ObjVal(copyID), nil
}

func cloneErrorObj(vm *VM, id ObjID, memo map[ObjID]ObjID, depth int) (Value, error) {
	// Resolve the matching standard error prototype from the error's name property.
	nk := vm.Intern("name")
	mk := vm.Intern("message")
	ck := vm.Intern("cause")
	nameVal := vm.GetObj(id, nk)
	errName := ""
	if nameVal.Kind == ValStr {
		errName = nameVal.Str
	}

	proto := resolveErrorProto(vm, errName)
	copyID := vm.Alloc(&Obj{Proto: proto, Kind: KindError})
	memo[id] = copyID

	// Copy hidden message and recursively clone cause if present as an own property.
	msgVal := vm.GetObj(id, mk)
	if msgVal.Kind != ValUndef {
		m, err := vm.StringOf(msgVal)
		if err != nil {
			return Undef(), err
		}
		vm.DefineHidden(copyID, mk, StrVal(m))
	}
	if vm.HasOwnProp(id, ck) {
		cause, err := cloneValue(vm, vm.GetObj(id, ck), memo, depth+1)
		if err != nil {
			return Undef(), err
		}
		vm.DefineHidden(copyID, ck, cause)
	}
	return ObjVal(copyID), nil
}

func resolveErrorProto(vm *VM, name string) ObjID {
	switch name {
	case "TypeError":
		return vm.Std.TypeErrorProto
	case "RangeError":
		return vm.Std.RangeErrorProto
	case "SyntaxError":
		return vm.Std.SyntaxErrorProto
	case "ReferenceError":
		return vm.Std.ReferenceErrorProto
	case "URIError":
		return vm.Std.URIErrorProto
	case "AggregateError":
		return vm.Std.AggregateErrorProto
	case "EvalError":
		if evalCtor, ok := vm.GetGlobal("EvalError").AsObj(); ok {
			if p, ok := vm.GetObj(evalCtor, vm.Intern("prototype")).AsObj(); ok {
				return p
			}
		}
		return vm.Std.ErrorProto
	default:
		return vm.Std.ErrorProto
	}
}

func cloneArray(vm *VM, id ObjID, o *Obj, memo map[ObjID]ObjID, depth int) (Value, error) {
	// Pre-allocate holes and register in memo before cloning elements to support cycles.
	items := make([]Value, len(o.Items))
	for i := range items {
		items[i] = Uninit()
	}
	copyID := vm.Alloc(&Obj{
		Proto:     vm.Std.ArrayProto,
		Kind:      KindArray,
		Items:     items,
		Sparse:    o.Sparse,
		SparseLen: o.SparseLen,
	})
	memo[id] = copyID

	for _, entry := range vm.OwnEntries(id) {
		val, err := cloneValue(vm, entry.Val, memo, depth+1)
		if err != nil {
			return Undef(), err
		}
		vm.Define(copyID, entry.Key, val)
	}
	return ObjVal(copyID), nil
}

func clonePlainObject(vm *VM, id ObjID, memo map[ObjID]ObjID, depth int) (Value, error) {
	// Allocate target object first so cyclic object graphs preserve reference identity.
	copyID := vm.NewObject()
	memo[id] = copyID
	for _, entry := range vm.OwnEntries(id) {
		val, err := cloneValue(vm, entry.Val, memo, depth+1)
		if err != nil {
			return Undef(), err
		}
		vm.Define(copyID, entry.Key, val)
	}
	return ObjVal(copyID), nil
}
