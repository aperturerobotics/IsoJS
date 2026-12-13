package ops

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"

	"github.com/aperturerobotics/isojs/value"
)

// Get performs a static member read (ob.k), invoking host-item hooks with computed=false.
func (vm *VM) Get(v Value, key Atom) (Value, error) {
	return vm.getComputed(v, key, false)
}

func (vm *VM) getComputed(v Value, key Atom, computed bool) (Value, error) {
	switch v.Tag {
	case TagObj:
		id := v.ID
		if key == vm.Names.Stack {
			res := vm.getStack(id)
			if res.Tag == TagUndef && vm.Heap.Get(id).Kind == KindHostItems {
				return vm.hostItemGet(id, vm.Heap.Get(id).HostHooks[0], key, computed)
			}
			return res, nil
		}
		res := vm.GetObj(id, key)
		if res.Tag == TagUninit {
			if vm.Hooks.AccessorRead != nil {
				return vm.Hooks.AccessorRead(vm, id, key)
			}
			return UndefVal(), nil
		}
		if res.Tag == TagUndef {
			o := vm.Heap.Get(id)
			switch o.Kind {
			case KindHostItems:
				return vm.hostItemGet(id, o.HostHooks[0], key, computed)
			case KindPromise:
				if !vm.HasKey(id, key) {
					return Value{}, vm.unawaited()
				}
			}
		}
		return res, nil

	case TagStr:
		text := vm.Atoms.Get(v.Str)
		if key == vm.Names.Length {
			return NumVal(float64(Len16(text))), nil
		}
		if idx, ok := vm.Atoms.Index(key); ok {
			if cu, found := CodeUnitAt(text, int(idx)); found {
				return vm.charStr(cu), nil
			}
			return UndefVal(), nil
		}
		return vm.GetObj(vm.Realm.StringProto, key), nil

	case TagNum:
		return vm.GetObj(vm.Realm.NumberProto, key), nil

	case TagBool:
		return vm.GetObj(vm.Realm.BooleanProto, key), nil

	case TagBig:
		return vm.GetObj(vm.bigintProto(), key), nil

	case TagSym:
		proto := vm.Realm.SymbolProto
		res := vm.GetObj(proto, key)
		if res.Tag == TagUninit && vm.Hooks.AccessorRead != nil {
			return vm.Hooks.AccessorRead(vm, proto, key)
		}
		return res, nil

	default:
		// Nullish bases report a property read error at the object site.
		k := vm.KeyText(key)
		base := "undefined"
		if v.Tag == TagNull {
			base = "null"
		}
		return Value{}, vm.nullishRead(base, k)
	}
}

// GetDestructured reads a property for destructuring; a missing key on a Promise reads as undefined.
func (vm *VM) GetDestructured(v Value, key Atom) (Value, error) {
	if v.Tag == TagObj && vm.isPromise(v.ID) {
		res := vm.GetObj(v.ID, key)
		if res.Tag == TagUninit && vm.Hooks.AccessorRead != nil {
			return vm.Hooks.AccessorRead(vm, v.ID, key)
		}
		return res, nil
	}
	return vm.Get(v, key)
}

// GetElemDestructured performs a computed destructuring read with key conversion.
func (vm *VM) GetElemDestructured(v, k Value) (Value, error) {
	if v.Tag == TagObj && vm.isPromise(v.ID) {
		a, err := vm.KeyOf(k)
		if err != nil {
			return Value{}, err
		}
		return vm.GetDestructured(v, a)
	}
	return vm.GetElem(v, k)
}

// KeyText returns the display text for a property key atom or well-known symbol.
func (vm *VM) KeyText(key Atom) string {
	if key <= SymLast {
		return symbolText(key)
	}
	return vm.Atoms.Text(key)
}

func (vm *VM) keyMessage(k Value) string {
	if k.Tag == TagObj {
		return vm.DescribeData(k)
	}
	return vm.quietString(k)
}

func (vm *VM) getStack(id ID) Value {
	key := vm.Names.Stack
	for cur := id; cur != 0; cur = vm.Heap.Get(cur).Proto {
		if p := vm.Heap.Get(cur).Props.Prop(key); p != nil {
			if p.Flags&PropPendingStack != 0 {
				p.Flags &^= PropPendingStack
				return p.Val
			}
			break
		}
	}
	return vm.GetObj(id, key)
}

// GetObj walks the prototype chain starting at id to read key.
func (vm *VM) GetObj(id ID, key Atom) Value {
	for cur := id; cur != 0; {
		o := vm.Heap.Get(cur)
		// Check kind-specific virtual properties before ordinary own properties.
		switch o.Kind {
		case KindArray:
			if idx, ok := vm.Atoms.Index(key); ok {
				if int(idx) < len(o.Items) && o.Items[idx].Tag != TagUninit {
					return o.Items[idx]
				}
			} else if key == vm.Names.Length && o.Flags&ObjSparse == 0 {
				return NumVal(float64(len(o.Items)))
			}

		case KindArguments:
			if idx, ok := vm.Atoms.Index(key); ok {
				if int(idx) < len(o.Items) && o.Items[idx].Tag != TagUninit {
					return o.Items[idx]
				}
			}

		case KindClosure, KindNative:
			if o.Props.Find(key) < 0 {
				if key == vm.Names.Name && o.Flags&ObjNameDeleted == 0 {
					return StrVal(vm.Atoms.AtomStr(o.FuncName))
				}
				if key == vm.Names.Length && o.Flags&ObjLengthDeleted == 0 {
					return NumVal(float64(o.FuncLen))
				}
			}

		case KindMap, KindSet:
			if cur == id && key == vm.Names.Size && o.MapData != nil {
				return NumVal(float64(o.MapData.Live))
			}

		case KindNamespace:
			if cur == id {
				if key <= SymLast {
					return UndefVal()
				}
				return vm.nsRef(id, key)
			}

		case KindExotic:
			if cur == id && vm.Hooks.ExoticGet != nil {
				if v, ok := vm.Hooks.ExoticGet(vm, id, key); ok {
					return v
				}
			}
		}

		// Inspect own properties on the current prototype level.
		if p := o.Props.Prop(key); p != nil {
			if p.Flags&PropAccessor == 0 {
				return p.Val
			}
			return vm.accessorRead(p.Val, ObjVal(id), key)
		}
		cur = o.Proto
	}
	return UndefVal()
}

func (vm *VM) nsRef(parent ID, name Atom) Value {
	// Allocate a child namespace path anchored to the same root.
	root := vm.Heap.Get(parent).NsRoot
	if root == 0 {
		root = name
	}
	id := vm.Heap.Alloc(&Obj{
		Kind:     KindNamespace,
		NsRoot:   root,
		NsParent: parent,
		NsName:   name,
	})
	return ObjVal(id)
}

func (vm *VM) accessorRead(pair Value, receiver Value, key Atom) Value {
	// Invoke the getter stored in the accessor pair with receiver as this.
	if pair.Tag != TagObj {
		return UndefVal()
	}
	getter := vm.Heap.Get(pair.ID).GetFn
	if getter.Tag == TagUndef || getter.Tag == TagNull {
		return UndefVal()
	}
	if vm.IsCallable(getter) {
		res, err := vm.call(getter, receiver, nil)
		if err != nil {
			return UndefVal()
		}
		return res
	}
	return UndefVal()
}

func (vm *VM) getCalling(id ID, key Atom) (Value, error) {
	// Respect own-property shadowing on the prototype chain and propagate getter errors.
	if pair, ok := vm.accessorOnChain(id, key); ok {
		if pair.Tag != TagObj {
			return UndefVal(), nil
		}
		getter := vm.Heap.Get(pair.ID).GetFn
		if getter.Tag == TagUndef || getter.Tag == TagNull {
			return UndefVal(), nil
		}
		return vm.call(getter, ObjVal(id), nil)
	}
	return vm.GetObj(id, key), nil
}

func (vm *VM) getCallingValue(v Value, key Atom) (Value, error) {
	if v.Tag == TagObj {
		return vm.getCalling(v.ID, key)
	}
	return vm.Get(v, key)
}

func (vm *VM) hostItemGet(id ID, getFn Value, key Atom, computed bool) (Value, error) {
	// Skip symbol keys, existing properties, and missing hooks.
	if key <= SymLast || vm.HasKey(id, key) || !vm.IsCallable(getFn) {
		return UndefVal(), nil
	}

	// Invoke the host get hook with opAccess temporarily disabled.
	k := vm.atomVal(key)
	outer := vm.OpAccess
	vm.OpAccess = false
	res, err := vm.call(getFn, ObjVal(id), []Value{k, BoolVal(computed)})
	vm.OpAccess = outer
	return res, err
}

func (vm *VM) hostItemSet(id ID, setFn Value, key Atom, val Value, computed bool) (bool, error) {
	// Decline a write the host does not own: symbols, a missing hook, or a key the
	// object already has.
	if key <= SymLast || !vm.IsCallable(setFn) || vm.HasKey(id, key) {
		return false, nil
	}

	// Invoke the host set hook with opAccess temporarily disabled.
	k := vm.atomVal(key)
	outer := vm.OpAccess
	vm.OpAccess = false
	_, err := vm.call(setFn, ObjVal(id), []Value{k, val, BoolVal(computed)})
	vm.OpAccess = outer
	return true, err
}

func (vm *VM) hostItemDelete(id ID, delFn Value, key Atom, computed bool) (bool, error) {
	// Decline unless the object has a callable delete hook.
	if !vm.IsCallable(delFn) {
		return false, nil
	}

	// Invoke the host delete hook with opAccess temporarily disabled.
	k := vm.atomVal(key)
	outer := vm.OpAccess
	vm.OpAccess = false
	res, err := vm.call(delFn, ObjVal(id), []Value{k, BoolVal(computed)})
	vm.OpAccess = outer
	if err != nil {
		return false, err
	}
	return vm.Truthy(res), nil
}

func (vm *VM) accessorsOnChain(id ID) bool {
	for cur := id; cur != 0; cur = vm.Heap.Get(cur).Proto {
		if vm.Heap.Get(cur).Flags&ObjAccessors != 0 {
			return true
		}
	}
	return false
}

func (vm *VM) accessorOnChain(id ID, key Atom) (Value, bool) {
	if !vm.accessorsOnChain(id) {
		return Value{}, false
	}
	for cur := id; cur != 0; cur = vm.Heap.Get(cur).Proto {
		if vm.HasOwn(cur, key) {
			if p := vm.Heap.Get(cur).Props.Prop(key); p != nil && p.Flags&PropAccessor != 0 {
				return p.Val, true
			}
			return Value{}, false
		}
	}
	return Value{}, false
}

func (vm *VM) primitiveAccessor(v Value, key Atom) (Value, bool) {
	var proto ID
	switch v.Tag {
	case TagStr:
		proto = vm.Realm.StringProto
	case TagNum:
		proto = vm.Realm.NumberProto
	case TagBool:
		proto = vm.Realm.BooleanProto
	case TagBig:
		if !vm.Realm.BigIntLoaded {
			proto = vm.Realm.ObjectProto
		} else {
			proto = vm.Realm.BigIntProto
		}
	case TagSym:
		proto = vm.Realm.SymbolProto
	default:
		return Value{}, false
	}
	return vm.accessorOnChain(proto, key)
}

func (vm *VM) inheritedAccessor(id ID, key Atom) (Value, bool) {
	proto := vm.Heap.Get(id).Proto
	if proto == 0 {
		return Value{}, false
	}
	return vm.accessorOnChain(proto, key)
}

func (vm *VM) accessorWrite(pair, receiver Value, key Atom, val Value) error {
	// A setter-less accessor rejects the write, naming the receiver.
	var setter Value
	if pair.Tag == TagObj {
		setter = vm.Heap.Get(pair.ID).SetFn
	}
	if setter.Tag == TagUndef || setter.Tag == TagNull {
		k := vm.KeyText(key)
		d := vm.DescribeData(receiver)
		return vm.typeError(fmt.Sprintf("Cannot set property '%s' of %s which has only a getter.", k, d))
	}
	if vm.OpAccess {
		cp := setter
		vm.SetterHit = &cp
		return nil
	}
	if vm.IsCallable(setter) {
		_, err := vm.call(setter, receiver, []Value{val})
		return err
	}
	if vm.ReadFault == nil {
		k := key
		vm.ReadFault = &k
	}
	return nil
}

func (vm *VM) missingElem(id ID, i int) Value {
	if v, ok := vm.inheritedElem(id, i); ok {
		return v
	}
	return UndefVal()
}

func (vm *VM) ownFarElem(id ID, i int) (Value, bool) {
	if vm.Heap.Get(id).Flags&ObjSparse == 0 {
		return Value{}, false
	}
	key, ok := vm.Atoms.Lookup(strconv.Itoa(i))
	if !ok {
		return Value{}, false
	}
	return vm.Heap.Get(id).Props.Get(key)
}

func (vm *VM) inheritedElem(id ID, i int) (Value, bool) {
	// A far sparse element of the object itself wins, then the prototype's own key
	// when it is interned.
	if v, ok := vm.ownFarElem(id, i); ok {
		return v, true
	}
	proto := vm.Heap.Get(id).Proto
	if proto == 0 {
		return Value{}, false
	}
	if key, ok := vm.Atoms.Lookup(strconv.Itoa(i)); ok {
		if vm.HasKey(proto, key) {
			return vm.GetObj(proto, key), true
		}
		return Value{}, false
	}
	for cur := proto; cur != 0; cur = vm.Heap.Get(cur).Proto {
		o := vm.Heap.Get(cur)
		if o.Kind == KindArray && i < len(o.Items) && o.Items[i].Tag != TagUninit {
			return o.Items[i], true
		}
	}
	return Value{}, false
}

// GetElem performs a computed bracket read (v[k]) with fast paths for arrays, typed arrays, and strings.
func (vm *VM) GetElem(v, k Value) (Value, error) {
	switch {
	case v.Tag == TagObj && k.Tag == TagNum:
		id := v.ID
		o := vm.Heap.Get(id)
		n := k.Num
		if o.Kind == KindArray {
			i := int(n)
			if float64(i) == n && i >= 0 && uint64(i) < MaxArrayIndex {
				if i < len(o.Items) && o.Items[i].Tag != TagUninit {
					return o.Items[i], nil
				}
				return vm.missingElem(id, i), nil
			}
		} else if o.Kind == KindBytes && o.Bytes != nil && o.Bytes.HasElements && !o.Bytes.IsBig {
			i := int(n)
			if float64(i) == n && i >= 0 {
				if x, ok := o.Bytes.GetNum(i); ok {
					return NumVal(x), nil
				}
				return UndefVal(), nil
			}
		}
		if vm.isNamespace(id) {
			return Value{}, vm.namespaceKeyError(id)
		}

	case v.Tag == TagObj && k.Tag == TagSym && vm.isNamespace(v.ID):
		return Value{}, vm.namespaceKeyError(v.ID)

	case v.Tag == TagStr && k.Tag == TagNum:
		i := int(k.Num)
		if float64(i) == k.Num && i >= 0 {
			if cu, ok := CodeUnitAt(vm.Atoms.Get(v.Str), i); ok {
				return vm.charStr(cu), nil
			}
			return UndefVal(), nil
		}

	case v.IsNullish():
		km := vm.keyMessage(k)
		base := "undefined"
		if v.Tag == TagNull {
			base = "null"
		}
		return Value{}, vm.nullishRead(base, km)
	}

	a, err := vm.KeyOf(k)
	if err != nil {
		return Value{}, err
	}
	return vm.getComputed(v, a, true)
}

// KeyOf converts a runtime Value into a property key Atom (ToPropertyKey).
func (vm *VM) KeyOf(k Value) (Atom, error) {
	switch k.Tag {
	case TagStr:
		return vm.Atoms.InternID(k.Str), nil
	case TagNum:
		return vm.Atoms.Intern(value.NumToString(k.Num)), nil
	case TagSym:
		return k.Sym, nil
	case TagBig:
		return vm.Atoms.Intern(vm.Heap.BigInts[k.ID].String()), nil
	case TagObj:
		p, err := vm.PrimitiveOf(k, HintString)
		if err != nil {
			return 0, vm.atSite(err, SiteKey)
		}
		if p.Tag == TagObj {
			s, err := vm.StringOf(p)
			if err != nil {
				return 0, err
			}
			return vm.Atoms.InternID(s), nil
		}
		return vm.KeyOf(p)
	case TagBool:
		if k.Bool {
			return vm.Atoms.Intern("true"), nil
		}
		return vm.Atoms.Intern("false"), nil
	case TagNull:
		return vm.Atoms.Intern("null"), nil
	default:
		return vm.Atoms.Intern("undefined"), nil
	}
}

func (vm *VM) isNamespace(id ID) bool {
	return vm.Heap.Get(id).Kind == KindNamespace
}

func (vm *VM) isPromise(id ID) bool {
	return vm.Heap.Get(id).Kind == KindPromise
}

// ---------- circularity checks ----------

func (vm *VM) circularError(label string) error {
	return vm.invalidData(fmt.Sprintf("%s contains a circular value.", label))
}

func isTraversableDataKind(k ObjKindTag) bool {
	switch k {
	case KindArray, KindArguments, KindOrdinary, KindHostItems, KindError:
		return true
	default:
		return false
	}
}

func (vm *VM) reachesContainer(container, start ID) bool {
	// The walk only starts in an array, arguments or plain data object.
	const inlineCap = 8
	if !isTraversableDataKind(vm.Heap.Get(start).Kind) {
		return false
	}

	// Fast stack-allocated DFS for shallow object graphs before spilling to heap.
	var pending [inlineCap]ID
	var seen [inlineCap]ID
	pending[0] = start
	pLen := 1
	sLen := 0

	// Visit the pending objects depth first, stopping at the container and
	// skipping those already seen.
	for pLen > 0 {
		pLen--
		id := pending[pLen]
		if id == container {
			return true
		}
		alreadySeen := false
		for i := 0; i < sLen; i++ {
			if seen[i] == id {
				alreadySeen = true
				break
			}
		}
		if alreadySeen {
			continue
		}
		if sLen == inlineCap {
			return vm.reachesContainerSlow(container, id, pending[:pLen], seen[:sLen])
		}
		seen[sLen] = id
		sLen++

		o := vm.Heap.Get(id)
		spill := false
		if o.Kind == KindArray || o.Kind == KindArguments {
			for _, v := range o.Items {
				if child, ok := v.AsObj(); ok {
					if child == container {
						return true
					}
					if pLen == inlineCap {
						spill = true
						break
					}
					pending[pLen] = child
					pLen++
				}
			}
		} else if !isTraversableDataKind(o.Kind) {
			continue
		}

		if !spill {
			for i := range o.Props.Items {
				p := &o.Props.Items[i]
				if p.Flags&PropAccessor != 0 {
					continue
				}
				if child, ok := p.Val.AsObj(); ok {
					if child == container {
						return true
					}
					if pLen == inlineCap {
						spill = true
						break
					}
					pending[pLen] = child
					pLen++
				}
			}
		}

		if spill {
			sLen--
			return vm.reachesContainerSlow(container, id, pending[:pLen], seen[:sLen])
		}
	}
	return false
}

func (vm *VM) reachesContainerSlow(container, current ID, restPending, priorSeen []ID) bool {
	// Heap-backed iterative DFS for deep or wide object graphs.
	pending := make([]ID, 0, len(restPending)+16)
	pending = append(pending, restPending...)
	pending = append(pending, current)
	seen := make(map[ID]struct{}, len(priorSeen)+16)
	for _, id := range priorSeen {
		seen[id] = struct{}{}
	}

	// Visit the pending objects depth first, stopping at the container and
	// skipping those already seen.
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if id == container {
			return true
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}

		o := vm.Heap.Get(id)
		if o.Kind == KindArray || o.Kind == KindArguments {
			for _, v := range o.Items {
				if child, ok := v.AsObj(); ok {
					pending = append(pending, child)
				}
			}
		} else if !isTraversableDataKind(o.Kind) {
			continue
		}

		for i := range o.Props.Items {
			p := &o.Props.Items[i]
			if p.Flags&PropAccessor == 0 {
				if child, ok := p.Val.AsObj(); ok {
					pending = append(pending, child)
				}
			}
		}
	}
	return false
}

// RejectCircular rejects storing v into container when container is reachable from v.
func (vm *VM) RejectCircular(container ID, v Value, label string) error {
	// A non-object cannot reach the container, the container itself closes a
	// cycle, and an uncontained container needs no walk.
	start, ok := v.AsObj()
	if !ok {
		return nil
	}
	if start == container {
		return vm.circularError(label)
	}
	if !vm.Heap.IsContained(container) {
		return nil
	}
	if vm.reachesContainer(container, start) {
		return vm.circularError(label)
	}
	return nil
}

// CheckAssignment checks whether assigning v into o would create a circular reference.
func (vm *VM) CheckAssignment(o, v Value) error {
	if o.Tag == TagObj && v.Tag == TagObj {
		label := "Object assignment result"
		if vm.Heap.Get(o.ID).Kind == KindArray {
			label = "Array assignment result"
		}
		return vm.RejectCircular(o.ID, v, label)
	}
	return nil
}

// CheckAssignmentAt checks circularity for writing key on o, allowing accessors and host-item setters.
func (vm *VM) CheckAssignmentAt(o Value, key Atom, v Value) error {
	err := vm.CheckAssignment(o, v)
	if err != nil && o.Tag == TagObj {
		id := o.ID
		if _, hasAcc := vm.accessorOnChain(id, key); hasAcc {
			return nil
		}
		obj := vm.Heap.Get(id)
		if key > SymLast && obj.Kind == KindHostItems && vm.IsCallable(obj.HostHooks[1]) && !vm.HasKey(id, key) {
			return nil
		}
	}
	return err
}

// ---------- property writes ----------

// Set performs a static member write (v.key = val) with computed=false.
func (vm *VM) Set(v Value, key Atom, val Value) error {
	return vm.setComputed(v, key, val, false)
}

func (vm *VM) setComputed(v Value, key Atom, val Value, computed bool) error {
	// Objects write directly, nullish values throw, and a primitive writes only
	// through a setter it inherits.
	switch v.Tag {
	case TagObj:
		return vm.setObjComputed(v.ID, key, val, computed)
	case TagUndef, TagNull, TagUninit:
		k := vm.KeyText(key)
		base := "undefined"
		if v.Tag == TagNull {
			base = "null"
		}
		return vm.nullishRead(base, k)
	case TagStr:
		if _, isIdx := vm.Atoms.Index(key); key == vm.Names.Length || isIdx {
			return vm.typeError("Only data fields may be assigned.")
		}
		if pair, ok := vm.primitiveAccessor(v, key); ok {
			return vm.accessorWrite(pair, v, key, val)
		}
	case TagNum, TagBool, TagBig, TagSym:
		if pair, ok := vm.primitiveAccessor(v, key); ok {
			return vm.accessorWrite(pair, v, key, val)
		}
	}

	// Non-object writes without an inherited setter fail with a TypeError.
	k := vm.KeyText(key)
	t := vm.TypeOf(v)
	var text string
	if v.Tag == TagSym {
		text = symbolText(v.Sym)
	} else {
		sid, err := vm.StringOf(v)
		if err != nil {
			return err
		}
		text = vm.Atoms.Get(sid)
	}
	return vm.typeError(fmt.Sprintf("Cannot create property '%s' on %s '%s'.", k, t, text))
}

// SetObj performs a static member write on heap object id with computed=false.
func (vm *VM) SetObj(id ID, key Atom, val Value) error {
	return vm.setObjComputed(id, key, val, false)
}

func (vm *VM) setObjComputed(id ID, key Atom, val Value, computed bool) error {
	// Promises refuse new keys and host item objects try their set hook first.
	o := vm.Heap.Get(id)
	switch o.Kind {
	case KindPromise:
		if !vm.HasKey(id, key) {
			return vm.unawaited()
		}
	case KindHostItems:
		handled, err := vm.hostItemSet(id, o.HostHooks[1], key, val, computed)
		if handled {
			return err
		}
	}

	// Mark the stored value as contained and cache the key facts the kind-specific
	// rules need.
	vm.Heap.MarkContained(val)
	o = vm.Heap.Get(id)
	flags := o.Flags
	lengthKey := vm.Names.Length
	idx, isIndex := vm.Atoms.Index(key)
	isNameOrLength := key == lengthKey || key == vm.Names.Name

	// Handle kind-specific write semantics before general property slots.
	switch o.Kind {
	case KindArray:
		if isIndex {
			return vm.setArrayIndex(id, key, int(idx), val)
		}
		if key == lengthKey {
			return vm.setArrayLength(id, key, val)
		}

	case KindArguments:
		if isIndex && int(idx) < len(o.Items) {
			if flags&ObjFrozen != 0 {
				return vm.readOnlyError(key)
			}
			if o.Items[idx].Tag == TagUninit && flags&ObjNonExtensible != 0 {
				return vm.notExtensibleError(key)
			}
			o.Items[idx] = val
			return nil
		}

	case KindClosure, KindNative, KindBound:
		if isNameOrLength {
			return vm.readOnlyError(key)
		}

	case KindNamespace:
		return vm.typeError("Only data fields may be assigned.")

	case KindExotic:
		if vm.Hooks.ExoticSet != nil {
			if handled, err := vm.Hooks.ExoticSet(vm, id, key, val); handled {
				return err
			}
		}
	}

	// Update an existing own property or create a new one.
	if propIdx := o.Props.Find(key); propIdx >= 0 {
		p := &o.Props.Items[propIdx]
		if p.Flags&PropAccessor != 0 {
			return vm.accessorWrite(p.Val, ObjVal(id), key, val)
		}
		if p.Val.Tag == TagUninit {
			text := vm.Atoms.Text(key)
			if id == vm.Realm.URLProto && text != "origin" && text != "searchParams" {
				return vm.typeError(fmt.Sprintf("Incompatible receiver for URL.prototype.%s.", text))
			}
			return vm.onlyGetter(ObjVal(id), key)
		}
		if flags&ObjFrozen != 0 || p.Flags&PropWritable == 0 {
			return vm.readOnlyError(key)
		}
		vm.guard(id, key)
		p.Val = val
		p.Flags &^= PropPendingStack
		return nil
	}

	// Reaching here the key is new: an inherited setter runs, a built-in accessor
	// may refuse, and a non-extensible object rejects the new key.
	if pair, ok := vm.inheritedAccessor(id, key); ok {
		return vm.accessorWrite(pair, ObjVal(id), key, val)
	}
	if err := vm.builtinAccessorWrite(id, key); err != nil {
		return err
	}
	if flags&ObjNonExtensible != 0 {
		return vm.notExtensibleError(key)
	}
	vm.guard(id, key)
	vm.Heap.Get(id).Props.PushNew(key, val, PropDefault)
	return nil
}

func (vm *VM) setArrayIndex(id ID, key Atom, i int, val Value) error {
	// A frozen array rejects the write, and an existing element is overwritten in
	// place.
	o := vm.Heap.Get(id)
	flags := o.Flags
	if flags&ObjFrozen != 0 {
		return vm.readOnlyError(key)
	}
	if i < len(o.Items) && o.Items[i].Tag != TagUninit {
		o.Items[i] = val
		return nil
	}

	// Holes and new elements check inherited accessors first.
	if pair, ok := vm.inheritedAccessor(id, key); ok {
		return vm.accessorWrite(pair, ObjVal(id), key, val)
	}
	o = vm.Heap.Get(id)
	if o.Kind != KindArray {
		return nil
	}
	if flags&ObjNonExtensible != 0 {
		return vm.notExtensibleError(key)
	}
	if i < len(o.Items) {
		o.Items[i] = val
		return nil
	}
	if flags&ObjSparse != 0 || i >= MaxArrayLen {
		vm.sparseSet(id, key, i, val)
		return nil
	}
	if i == len(o.Items) {
		o.Items = append(o.Items, val)
	} else {
		vm.writePastEnd(id, i, val)
	}
	return nil
}

func (vm *VM) setArrayLength(id ID, key Atom, val Value) error {
	// A frozen array rejects the write, and the new length is read as a number.
	o := vm.Heap.Get(id)
	if o.Flags&ObjFrozen != 0 {
		return vm.readOnlyError(key)
	}
	var n float64
	if val.Tag == TagNum {
		n = val.Num
	} else {
		var err error
		n, err = vm.NumberOf(val)
		if err != nil {
			return err
		}
	}
	if math.IsNaN(n) || n < 0 || math.Trunc(n) != n || n > MaxArrayLen {
		return vm.rangeError("Invalid array length")
	}
	targetLen := int(n)
	if o.Flags&ObjSparse != 0 {
		vm.unsparse(id, targetLen)
		return nil
	}

	// Resize dense array storage and account for newly allocated holes.
	oldLen := len(o.Items)
	if targetLen > oldLen {
		grown := targetLen - oldLen
		o.Items = slices.Grow(o.Items, grown)
		for j := 0; j < grown; j++ {
			o.Items = append(o.Items, UninitVal())
		}
		vm.Heap.Bytes += uint64(grown) * ElementBytes
	} else {
		o.Items = o.Items[:targetLen]
	}
	return nil
}

func (vm *VM) guard(id ID, key Atom) {
	if (key == SymIterator && id == vm.Realm.ArrayProto) ||
		(key == vm.Names.Next && id == vm.Realm.IterProto) {
		vm.ArraysWalked = false
	}
}

func (vm *VM) arrayWalked(id ID) bool {
	o := vm.Heap.Get(id)
	return vm.ArraysWalked &&
		o.Proto == vm.Realm.ArrayProto &&
		(o.Props.Len() == 0 || o.Props.Find(SymIterator) < 0)
}

func (vm *VM) onlyGetter(receiver Value, key Atom) error {
	k := vm.KeyText(key)
	d := vm.DescribeData(receiver)
	return vm.typeError(fmt.Sprintf("Cannot set property '%s' of %s which has only a getter.", k, d))
}

func (vm *VM) builtinAccessorWrite(id ID, key Atom) error {
	for cur := vm.Heap.Get(id).Proto; cur != 0; cur = vm.Heap.Get(cur).Proto {
		if p := vm.Heap.Get(cur).Props.Prop(key); p != nil {
			if p.Val.Tag != TagUninit {
				return nil
			}
			text := vm.Atoms.Text(key)
			if cur == vm.Realm.URLProto && text != "origin" && text != "searchParams" {
				return vm.typeError(fmt.Sprintf("Incompatible receiver for URL.prototype.%s.", text))
			}
			return vm.onlyGetter(ObjVal(id), key)
		}
		if vm.HasOwn(cur, key) {
			return nil
		}
	}
	return nil
}

func (vm *VM) readOnlyError(key Atom) error {
	return vm.typeError(fmt.Sprintf("Cannot assign to read only property '%s'.", vm.KeyText(key)))
}

func (vm *VM) notExtensibleError(key Atom) error {
	return vm.typeError(fmt.Sprintf("Cannot add property %s, object is not extensible.", vm.KeyText(key)))
}

// SetElem performs a computed bracket write (v[k] = val) with fast paths for typed and dense arrays.
func (vm *VM) SetElem(v, k, val Value) error {
	// Namespace objects reject numeric and symbol keys, and typed arrays and dense
	// arrays take integer writes without the general path.
	if v.Tag == TagObj && (k.Tag == TagNum || k.Tag == TagSym) && vm.isNamespace(v.ID) {
		return vm.namespaceKeyError(v.ID)
	}
	if v.Tag == TagObj && k.Tag == TagNum && val.Tag == TagNum {
		o := vm.Heap.Get(v.ID)
		if o.Kind == KindBytes && o.Bytes != nil && o.Bytes.HasElements && !o.Bytes.IsBig {
			i := int(k.Num)
			if float64(i) == k.Num && i >= 0 {
				o.Bytes.SetNum(i, val.Num)
				return nil
			}
		}
	}
	if v.Tag == TagObj && k.Tag == TagNum {
		o := vm.Heap.Get(v.ID)
		if o.Flags == 0 && o.Kind == KindArray {
			i := int(k.Num)
			if float64(i) == k.Num && i >= 0 {
				if i < len(o.Items) {
					o.Items[i] = val
					vm.Heap.MarkContained(val)
					return nil
				}
				if i == len(o.Items) {
					o.Items = append(o.Items, val)
					vm.Heap.MarkContained(val)
					return nil
				}
			}
		}
	}
	if v.IsNullish() {
		km := vm.keyMessage(k)
		base := "undefined"
		if v.Tag == TagNull {
			base = "null"
		}
		return vm.nullishRead(base, km)
	}
	a, err := vm.KeyOf(k)
	if err != nil {
		return err
	}
	return vm.setComputed(v, a, val, true)
}

func (vm *VM) writePastEnd(id ID, i int, val Value) {
	// Only arrays grow past their end.
	o := vm.Heap.Get(id)
	if o.Kind != KindArray {
		return
	}

	// Fill intermediate slots with Uninit holes and charge heap accounting.
	grown := i + 1 - len(o.Items)
	o.Items = slices.Grow(o.Items, grown)
	for len(o.Items) < i {
		o.Items = append(o.Items, UninitVal())
	}
	o.Items = append(o.Items, val)
	vm.Heap.Bytes += uint64(grown) * ElementBytes
}

// Define defines an own enumerable writable data property on id.
func (vm *VM) Define(id ID, key Atom, val Value) {
	vm.Heap.MarkContained(val)
	o := vm.Heap.Get(id)
	if o.Kind == KindOrdinary {
		o.Props.DefineField(key, val)
		vm.guard(id, key)
		return
	}
	vm.defineOther(id, key, val)
}

func (vm *VM) defineOther(id ID, key Atom, val Value) {
	// An index write on an array lands in the dense items, past the end, or in the
	// sparse properties, and any other key is a field.
	idx, isIndex := vm.Atoms.Index(key)
	o := vm.Heap.Get(id)
	if o.Kind == KindArray && isIndex {
		i := int(idx)
		if i < len(o.Items) {
			o.Items[i] = val
		} else if i < MaxArrayLen && o.Flags&ObjSparse == 0 {
			if i == len(o.Items) {
				o.Items = append(o.Items, val)
			} else {
				vm.writePastEnd(id, i, val)
			}
		} else {
			vm.sparseSet(id, key, i, val)
		}
		return
	}
	o.Props.DefineField(key, val)
	vm.guard(id, key)
}

// DefineHidden defines a non-enumerable own data property on id.
func (vm *VM) DefineHidden(id ID, key Atom, val Value) {
	vm.Heap.MarkContained(val)
	vm.Heap.Get(id).Props.Insert(key, val, PropHidden)
}

// ---------- deletion & existence ----------

// Delete performs a static property deletion (delete v.key) with computed=false.
func (vm *VM) Delete(v Value, key Atom) (bool, error) {
	return vm.deleteComputed(v, key, false)
}

func (vm *VM) deleteComputed(v Value, key Atom, computed bool) (bool, error) {
	// A primitive takes the primitive delete rules, and an object is checked for
	// the hooks of its kind.
	if v.Tag != TagObj {
		return vm.deletePrimitive(v, key)
	}
	id := v.ID
	o := vm.Heap.Get(id)

	// Exotic objects and host item objects handle the delete themselves.
	if o.Kind == KindExotic && vm.Hooks.ExoticDelete != nil {
		if handled, ok, err := vm.Hooks.ExoticDelete(vm, id, key); handled {
			return ok, err
		}
	}
	if o.Kind == KindHostItems && key > SymLast && !vm.HasKey(id, key) {
		ok, err := vm.hostItemDelete(id, o.HostHooks[2], key, computed)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
		return false, vm.typeError(fmt.Sprintf("Cannot delete property '%s'.", vm.KeyText(key)))
	}

	// Cache the key facts the kind-specific rules need.
	flags := o.Flags
	idx, isIndex := vm.Atoms.Index(key)
	fixed := flags&(ObjFrozen|ObjSealed) != 0
	ownFnKey := vm.ownNameOrLength(flags, key)

	// Evaluate kind-specific deletion rules before falling back to own properties.
	refused := false
	switch o.Kind {
	case KindNamespace:
		return false, vm.invalidData("Only data fields may be deleted.")

	case KindArray:
		if key == vm.Names.Length {
			refused = true
		} else if isIndex {
			i := int(idx)
			if i < len(o.Items) {
				if o.Items[i].Tag != TagUninit {
					if fixed {
						refused = true
					} else {
						o.Items[i] = UninitVal()
						return true, nil
					}
				}
			} else {
				refused = fixed && o.Props.Find(key) >= 0
			}
		} else if pIdx := o.Props.Find(key); pIdx >= 0 {
			refused = fixed || o.Props.Items[pIdx].Flags&PropFixed != 0
		}

	case KindArguments:
		if isIndex {
			i := int(idx)
			if i < len(o.Items) {
				if o.Items[i].Tag != TagUninit {
					if fixed {
						refused = true
					} else {
						o.Items[i] = UninitVal()
						return true, nil
					}
				}
			} else {
				refused = fixed && o.Props.Find(key) >= 0
			}
		} else if pIdx := o.Props.Find(key); pIdx >= 0 {
			refused = fixed || o.Props.Items[pIdx].Flags&PropFixed != 0
		}

	case KindClosure, KindNative:
		if ownFnKey && o.Props.Find(key) < 0 {
			if !fixed {
				if key == vm.Names.Name {
					o.Flags |= ObjNameDeleted
				} else {
					o.Flags |= ObjLengthDeleted
				}
				return true, nil
			}
			refused = true
		} else if pIdx := o.Props.Find(key); pIdx >= 0 {
			refused = fixed || o.Props.Items[pIdx].Flags&PropFixed != 0
		}

	default:
		if pIdx := o.Props.Find(key); pIdx >= 0 {
			refused = fixed || o.Props.Items[pIdx].Flags&PropFixed != 0
		}
	}

	// A refused delete throws, and otherwise the property is removed.
	if refused {
		return false, vm.typeError(fmt.Sprintf("Cannot delete property '%s'.", vm.KeyText(key)))
	}
	if o.Props.Remove(key) {
		vm.guard(id, key)
	}
	return true, nil
}

func (vm *VM) deletePrimitive(v Value, key Atom) (bool, error) {
	if v.IsNullish() {
		base := "undefined"
		if v.Tag == TagNull {
			base = "null"
		}
		return false, vm.nullishRead(base, vm.KeyText(key))
	}
	return false, vm.invalidData("Only data fields may be deleted.")
}

// HasProperty implements the JavaScript 'in' operator (k in o).
func (vm *VM) HasProperty(o, k Value) (bool, error) {
	// Fast path for non-negative int32 indices on arrays (holes are not inherited).
	if o.Tag == TagObj && k.Tag == TagNum && k.Num >= 0 && k.Num == float64(int32(k.Num)) {
		obj := vm.Heap.Get(o.ID)
		if obj.Kind == KindArray {
			i := int(k.Num)
			if i < len(obj.Items) && obj.Items[i].Tag != TagUninit {
				return true, nil
			}
			_, found := vm.ownFarElem(o.ID, i)
			return found, nil
		}
	}
	if o.Tag == TagObj && !vm.isNamespace(o.ID) && !vm.IsOpaqueOperand(k) {
		key, err := vm.KeyOf(k)
		if err != nil {
			return false, err
		}
		return vm.HasKey(o.ID, key), nil
	}
	if vm.IsOpaqueOperand(o) || vm.IsOpaqueOperand(k) {
		return false, vm.invalidData("Binary operators require data values.")
	}
	return false, vm.typeError("The 'in' operator requires a data object on the right-hand side.")
}

// HasKey reports whether id or any object on its prototype chain has key.
func (vm *VM) HasKey(id ID, key Atom) bool {
	for cur := id; cur != 0; cur = vm.Heap.Get(cur).Proto {
		if vm.HasOwn(cur, key) {
			return true
		}
	}
	return false
}

func (vm *VM) ownNameOrLength(flags uint8, key Atom) bool {
	return (key == vm.Names.Name && flags&ObjNameDeleted == 0) ||
		(key == vm.Names.Length && flags&ObjLengthDeleted == 0)
}

// HasOwn reports whether id itself defines key as an own property.
func (vm *VM) HasOwn(id ID, key Atom) bool {
	o := vm.Heap.Get(id)
	switch o.Kind {
	case KindArray, KindArguments:
		if idx, ok := vm.Atoms.Index(key); ok {
			if int(idx) < len(o.Items) && o.Items[idx].Tag != TagUninit {
				return true
			}
		} else if key == vm.Names.Length && o.Kind == KindArray {
			return true
		}
	case KindClosure, KindNative:
		if vm.ownNameOrLength(o.Flags, key) {
			return true
		}
	case KindExotic:
		if vm.Hooks.ExoticHasOwn != nil && vm.Hooks.ExoticHasOwn(vm, id, key) {
			return true
		}
	}
	return o.Props.Find(key) >= 0
}

// InstanceOf implements the JavaScript instanceof operator (v instanceof c).
func (vm *VM) InstanceOf(v, c Value) (bool, error) {
	// The right side must be a callable with a prototype object, and a non-object
	// left side is never an instance.
	if c.Tag != TagObj || !vm.IsCallable(c) || vm.isNamespace(c.ID) {
		return false, vm.typeError("The right-hand side of 'instanceof' is not callable.")
	}
	protoVal := vm.GetObj(c.ID, vm.Names.Prototype)
	if protoVal.Tag != TagObj {
		return false, vm.typeError("The right-hand side of 'instanceof' has no 'prototype' object.")
	}
	if v.Tag != TagObj || vm.isNamespace(v.ID) {
		return false, nil
	}
	for cur := vm.Heap.Get(v.ID).Proto; cur != 0; cur = vm.Heap.Get(cur).Proto {
		if cur == protoVal.ID {
			return true, nil
		}
	}
	return false, nil
}

// ---------- sparse & dense array helpers ----------

// ArrayLen returns the logical length of array id, accounting for sparse arrays.
func (vm *VM) ArrayLen(id ID) int {
	o := vm.Heap.Get(id)
	if o.Kind != KindArray {
		return 0
	}
	if o.Flags&ObjSparse != 0 {
		if v, ok := o.Props.Get(vm.Names.Length); ok && v.Tag == TagNum {
			return int(v.Num)
		}
		return 0
	}
	return len(o.Items)
}

func (vm *VM) sparseSet(id ID, key Atom, i int, val Value) {
	// Mark the array sparse, store the element, and extend the length when it lies
	// past the end.
	curLen := vm.ArrayLen(id)
	o := vm.Heap.Get(id)
	o.Flags |= ObjSparse
	o.Props.Insert(key, val, PropDefault)
	if i >= curLen {
		o.Props.Insert(vm.Names.Length, NumVal(float64(i+1)), 0)
	}
}

// SparseTail returns the sorted (index, value) entries stored past the dense prefix of array id.
func (vm *VM) SparseTail(id ID) []SparseEntry {
	// Collect the integer-keyed properties and order them by index.
	o := vm.Heap.Get(id)
	var tail []SparseEntry
	for i := range o.Props.Items {
		p := &o.Props.Items[i]
		if idx, ok := vm.Atoms.Index(p.Key); ok {
			tail = append(tail, SparseEntry{Index: int(idx), Val: p.Val})
		}
	}
	sort.Slice(tail, func(i, j int) bool {
		return tail[i].Index < tail[j].Index
	})
	return tail
}

func (vm *VM) unsparse(id ID, n int) {
	// Remember the sparse tail, then drop the integer keys and the explicit length
	// from the properties.
	tail := vm.SparseTail(id)
	lk := vm.Names.Length
	o := vm.Heap.Get(id)

	// Remove sparse index properties and the explicit length property in a single O(N) pass.
	o.Props.retain(func(p Prop) bool {
		if p.Key == lk {
			return false
		}
		_, isIdx := vm.Atoms.Index(p.Key)
		return !isIdx
	})
	o.Flags &^= ObjSparse

	// Only arrays have dense items to rebuild: resize to the target length with
	// holes, then restore the tail entries that fit.
	if o.Kind != KindArray {
		return
	}
	if n > len(o.Items) {
		o.Items = slices.Grow(o.Items, n-len(o.Items))
		for len(o.Items) < n {
			o.Items = append(o.Items, UninitVal())
		}
	} else {
		o.Items = o.Items[:n]
	}
	for _, e := range tail {
		if e.Index < n {
			o.Items[e.Index] = e.Val
		}
	}
}

// Densify converts a sparse array back to dense storage, failing if its length exceeds MaxArrayLen.
func (vm *VM) Densify(id ID) error {
	// A dense array needs no work, a length above the maximum fails, and otherwise
	// the tail folds back into the items.
	if vm.Heap.Get(id).Flags&ObjSparse == 0 {
		return nil
	}
	n := vm.ArrayLen(id)
	if n > MaxArrayLen {
		return vm.rangeError("Invalid array length.")
	}
	vm.unsparse(id, n)
	return nil
}

// ---------- enumeration & copying ----------

func (vm *VM) namespaceRoot(id ID) string {
	root := vm.Heap.Get(id).NsRoot
	if root == 0 {
		return "namespace"
	}
	return vm.Atoms.Text(root)
}

func (vm *VM) namespaceKeyError(id ID) error {
	msg := fmt.Sprintf("%s paths must use string property names.", vm.namespaceRoot(id))
	return vm.atSite(vm.typeError(msg), SiteKey)
}

func (vm *VM) nullishRead(base, key string) error {
	msg := fmt.Sprintf("Cannot read properties of %s (reading '%s').", base, key)
	return vm.atSite(vm.typeError(msg), SiteObject)
}

func (vm *VM) unawaited() error {
	return vm.atSite(vm.invalidData(unawaitedPromiseMsg), SiteObject)
}

// OwnKeys returns an object's own enumerable string keys in ECMAScript property order
// (array indices ascending, then string keys in insertion order).
func (vm *VM) OwnKeys(id ID) []Atom {
	// A namespace lists the names its host supplies, or none when there is no hook
	// or it fails.
	if vm.isNamespace(id) {
		if vm.Hooks.NamespaceNames != nil {
			names, err := vm.Hooks.NamespaceNames(vm, id)
			if err == nil {
				return names
			}
		}
		return nil
	}

	// Arrays, arguments and exotic objects list their indices first.
	var out []Atom
	o := vm.Heap.Get(id)
	switch o.Kind {
	case KindArray, KindArguments:
		for i, v := range o.Items {
			if v.Tag != TagUninit {
				out = append(out, vm.Atoms.Intern(strconv.Itoa(i)))
			}
		}
	case KindExotic:
		for i := 0; i < o.ExoticLen; i++ {
			out = append(out, vm.Atoms.Intern(strconv.Itoa(i)))
		}
	}

	// Partition enumerable string properties into integer indices and insertion-ordered keys.
	type intKey struct {
		idx uint32
		key Atom
	}
	var ints []intKey
	var strs []Atom
	for i := range o.Props.Items {
		p := &o.Props.Items[i]
		if p.Flags&PropEnumerable == 0 || p.Key <= SymLast {
			continue
		}
		if idx, ok := vm.Atoms.Index(p.Key); ok {
			ints = append(ints, intKey{idx: idx, key: p.Key})
		} else {
			strs = append(strs, p.Key)
		}
	}
	if len(ints) > 0 {
		sort.Slice(ints, func(i, j int) bool { return ints[i].idx < ints[j].idx })
		for _, ik := range ints {
			out = append(out, ik.key)
		}
	}

	// Functions place enumerable length and name ahead of other string keys.
	if o.Kind == KindClosure || o.Kind == KindNative {
		lk, nk := vm.Names.Length, vm.Names.Name
		hasLen, hasName := false, false
		filtered := strs[:0]
		for _, k := range strs {
			switch k {
			case lk:
				hasLen = true
			case nk:
				hasName = true
			default:
				filtered = append(filtered, k)
			}
		}
		strs = filtered
		if hasLen {
			out = append(out, lk)
		}
		if hasName {
			out = append(out, nk)
		}
	}
	out = append(out, strs...)
	return out
}

// OwnEntries returns own enumerable string key-value pairs in property order.
func (vm *VM) OwnEntries(id ID) []Entry {
	// Plain objects and errors with only named data properties are read directly,
	// skipping the key ordering.
	o := vm.Heap.Get(id)
	if o.Kind == KindOrdinary || o.Kind == KindError {
		simple := true
		for i := range o.Props.Items {
			p := &o.Props.Items[i]
			if _, isIdx := vm.Atoms.Index(p.Key); isIdx || p.Flags&PropAccessor != 0 {
				simple = false
				break
			}
		}
		if simple {
			entries := make([]Entry, 0, len(o.Props.Items))
			for i := range o.Props.Items {
				p := &o.Props.Items[i]
				if p.Flags&PropEnumerable != 0 && p.Key > SymLast {
					entries = append(entries, Entry{Key: p.Key, Val: p.Val})
				}
			}
			return entries
		}
	}
	keys := vm.OwnKeys(id)
	entries := make([]Entry, len(keys))
	for i, k := range keys {
		entries[i] = Entry{Key: k, Val: vm.GetObj(id, k)}
	}
	return entries
}

// OwnSymbolEntries returns own enumerable well-known symbol entries of id.
func (vm *VM) OwnSymbolEntries(id ID) []Entry {
	// Gather the enumerable well-known symbol keys and read each value.
	o := vm.Heap.Get(id)
	var keys []Atom
	for i := range o.Props.Items {
		p := &o.Props.Items[i]
		if p.Key <= SymLast && p.Flags&PropEnumerable != 0 {
			keys = append(keys, p.Key)
		}
	}
	entries := make([]Entry, len(keys))
	for i, k := range keys {
		entries[i] = Entry{Key: k, Val: vm.GetObj(id, k)}
	}
	return entries
}

// CopyProps copies own enumerable string and symbol properties from src into target, skipping excluded keys.
func (vm *VM) CopyProps(target ID, src Value, excluded []Atom) error {
	// Build a lookup set when the exclusion list is non-trivial to avoid O(n*m) scans.
	var exclSet map[Atom]struct{}
	if len(excluded) > 4 {
		exclSet = make(map[Atom]struct{}, len(excluded))
		for _, k := range excluded {
			exclSet[k] = struct{}{}
		}
	}
	isExcluded := func(k Atom) bool {
		if exclSet != nil {
			_, ok := exclSet[k]
			return ok
		}
		return slices.Contains(excluded, k)
	}

	// Copy by source type: objects copy their own properties and strings copy
	// their code units.
	switch src.Tag {
	case TagObj:
		id := src.ID
		o := vm.Heap.Get(id)
		if (o.Kind == KindMap || o.Kind == KindSet || o.Kind == KindClosure || o.Kind == KindNative) && o.Props.Len() == 0 {
			return nil
		}
		if o.Flags&ObjAccessors != 0 {
			keys := vm.OwnKeys(id)
			for _, k := range keys {
				if isExcluded(k) {
					continue
				}
				v, err := vm.getCalling(id, k)
				if err != nil {
					return err
				}
				vm.Define(target, k, v)
			}
			var symKeys []Atom
			for i := range o.Props.Items {
				p := &o.Props.Items[i]
				if p.Key <= SymLast && p.Flags&PropEnumerable != 0 {
					symKeys = append(symKeys, p.Key)
				}
			}
			for _, k := range symKeys {
				if isExcluded(k) {
					continue
				}
				v, err := vm.getCalling(id, k)
				if err != nil {
					return err
				}
				vm.Define(target, k, v)
			}
			return nil
		}
		entries := vm.OwnEntries(id)
		entries = append(entries, vm.OwnSymbolEntries(id)...)
		for _, e := range entries {
			if !isExcluded(e.Key) {
				vm.Define(target, e.Key, e.Val)
			}
		}

	case TagStr:
		// Walk WTF-8 once in O(N) time instead of indexing UTF-16 from the start on every unit.
		text := vm.Atoms.Get(src.Str)
		unit := 0
		pos := 0
		var pending uint16
		for {
			cu, nextPos, nextPending, ok := nextUTF16Unit(text, pos, pending)
			if !ok {
				break
			}
			k := vm.Atoms.Intern(strconv.Itoa(unit))
			if !isExcluded(k) {
				vm.Define(target, k, vm.charStr(cu))
			}
			unit++
			pos, pending = nextPos, nextPending
		}
	}
	return nil
}

// ForInKeys returns the enumerable string property keys walked by for...in over v.
func (vm *VM) ForInKeys(v Value) []Value {
	switch v.Tag {
	case TagObj:
		// Track all own keys seen at nearer prototype levels in O(1) per key.
		seen := make(map[Atom]struct{})
		var exotics []ID
		var out []Value
		for cur := v.ID; cur != 0; cur = vm.Heap.Get(cur).Proto {
			o := vm.Heap.Get(cur)
			hasProto := o.Proto != 0
			for _, k := range vm.OwnKeys(cur) {
				_, shadowed := seen[k]
				if !shadowed && len(exotics) > 0 && vm.Hooks.ExoticHasOwn != nil {
					for _, exID := range exotics {
						if vm.Hooks.ExoticHasOwn(vm, exID, k) {
							shadowed = true
							break
						}
					}
				}
				if !shadowed {
					out = append(out, vm.atomVal(k))
				}
				if hasProto {
					seen[k] = struct{}{}
				}
			}
			if !hasProto {
				break
			}

			// Mark non-enumerable own keys at this level as shadowing deeper prototype levels.
			switch o.Kind {
			case KindArray:
				seen[vm.Names.Length] = struct{}{}
			case KindClosure, KindNative:
				if o.Flags&ObjNameDeleted == 0 {
					seen[vm.Names.Name] = struct{}{}
				}
				if o.Flags&ObjLengthDeleted == 0 {
					seen[vm.Names.Length] = struct{}{}
				}
			case KindExotic:
				exotics = append(exotics, cur)
			}
			for i := range o.Props.Items {
				if o.Props.Items[i].Flags&PropEnumerable == 0 {
					seen[o.Props.Items[i].Key] = struct{}{}
				}
			}
		}
		return out

	case TagStr:
		n := Len16(vm.Atoms.Get(v.Str))
		out := make([]Value, n)
		for i := 0; i < n; i++ {
			out[i] = vm.NewString(strconv.Itoa(i))
		}
		return out

	default:
		return nil
	}
}

// WithoutHoles copies items, replacing every Uninit hole with Undef.
func WithoutHoles(items []Value) []Value {
	out := make([]Value, len(items))
	for i, v := range items {
		if v.Tag == TagUninit {
			out[i] = UndefVal()
		} else {
			out[i] = v
		}
	}
	return out
}

// Props is an insertion-ordered list of own properties, indexed by key once
// it grows past a few entries.
type Props struct {
	// Items is the properties in insertion order.
	Items []Prop
	index map[Atom]int
}

// Len returns the number of properties.
func (p *Props) Len() int { return len(p.Items) }

// Find returns the position of key, or -1.
func (p *Props) Find(key Atom) int {
	if p.index != nil {
		if i, ok := p.index[key]; ok {
			return i
		}
		return -1
	}
	for i := range p.Items {
		if p.Items[i].Key == key {
			return i
		}
	}
	return -1
}

// Prop returns the property for key, or nil.
func (p *Props) Prop(key Atom) *Prop {
	if i := p.Find(key); i >= 0 {
		return &p.Items[i]
	}
	return nil
}

// Get returns the value stored under key.
func (p *Props) Get(key Atom) (Value, bool) {
	if i := p.Find(key); i >= 0 {
		return p.Items[i].Val, true
	}
	return Value{}, false
}

// PushNew appends a property known not to exist yet.
func (p *Props) PushNew(key Atom, val Value, flags uint8) {
	p.Items = append(p.Items, Prop{Key: key, Val: val, Flags: flags})
	if p.index != nil {
		p.index[key] = len(p.Items) - 1
	} else if len(p.Items) > propIndexMin {
		p.reindex()
	}
}

// Insert sets key's value and flags, appending it when absent.
func (p *Props) Insert(key Atom, val Value, flags uint8) {
	if i := p.Find(key); i >= 0 {
		p.Items[i].Val = val
		p.Items[i].Flags = flags
		return
	}
	p.PushNew(key, val, flags)
}

// DefineField defines key as an ordinary data property holding val.
func (p *Props) DefineField(key Atom, val Value) { p.Insert(key, val, PropDefault) }

// Remove deletes key, keeping the order of the rest; it reports whether key existed.
func (p *Props) Remove(key Atom) bool {
	// Splice the property out and rebuild the index positions behind it.
	i := p.Find(key)
	if i < 0 {
		return false
	}
	p.Items = append(p.Items[:i], p.Items[i+1:]...)
	if p.index != nil {
		p.reindex()
	}
	return true
}

// retain compacts p.Items in-place to entries where keep returns true and rebuilds the index once.
func (p *Props) retain(keep func(Prop) bool) {
	// Filter properties in-place and rebuild the hash index once at the end.
	out := p.Items[:0]
	for _, prop := range p.Items {
		if keep(prop) {
			out = append(out, prop)
		}
	}
	p.Items = out
	if p.index != nil {
		p.reindex()
	}
}

func (p *Props) reindex() {
	if len(p.Items) <= propIndexMin {
		p.index = nil
		return
	}
	p.index = make(map[Atom]int, len(p.Items))
	for i := range p.Items {
		p.index[p.Items[i].Key] = i
	}
}
