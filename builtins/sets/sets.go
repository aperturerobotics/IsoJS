// Package sets implements Map/Set additions (getOrInsert, getOrInsertComputed,
// Map.groupBy, Object.groupBy, Set composition methods) as well as WeakMap and WeakSet.
package sets

import (
	"math"

	"github.com/aperturerobotics/isojs/builtins/object"
	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

// Setup registers Map.groupBy, Object.groupBy, Map.prototype.getOrInsert*,
// Set composition methods, WeakMap, and WeakSet on vm.
func Setup(vm *runtime.VM) {
	// Attach Map static and prototype additions.
	mp := vm.Realm.MapProto
	vm.DefineMethod(mp, "getOrInsert", 2, mapGetOrInsert)
	vm.DefineMethod(mp, "getOrInsertComputed", 2, mapGetOrInsertComputed)
	if ctor, ok := vm.Obj(mp).GetOwn("constructor"); ok && ctor.Value.IsObj() {
		vm.DefineMethod(ctor.Value.Obj, "groupBy", 2, mapGroupBy)
	}

	// Attach Object.groupBy when Object constructor is present.
	op := vm.Realm.ObjectProto
	if ctor, ok := vm.Obj(op).GetOwn("constructor"); ok && ctor.Value.IsObj() {
		vm.DefineMethod(ctor.Value.Obj, "groupBy", 2, objectGroupBy)
	}

	// Attach the seven ECMAScript Set composition methods on Set.prototype.
	sp := vm.Realm.SetProto
	for _, name := range setMethodNames {
		methodName := name
		fn := vm.NewNativeFn(methodName, 1, setCompositionMethod, runtime.StrValue(methodName))
		vm.Obj(sp).SetOwn(methodName, fn, runtime.PropHidden)
	}

	// Register WeakMap and WeakSet constructors and prototypes.
	setupWeak(vm)
}

var setMethodNames = []string{
	"union",
	"intersection",
	"difference",
	"symmetricDifference",
	"isSubsetOf",
	"isSupersetOf",
	"isDisjointFrom",
}

// NewMap allocates a Map object on vm populated with optional [key, value] pairs.
func NewMap(vm *runtime.VM) runtime.Id {
	id := vm.Alloc(vm.Realm.MapProto, runtime.ObjMap)
	vm.Obj(id).MapData = runtime.NewOrderedMap()
	return id
}

// NewSet allocates a Set object on vm populated with initial values.
func NewSet(vm *runtime.VM, entries []runtime.Value) runtime.Id {
	// Insert each value using SameValueZero normalization (-0 -> +0).
	id := vm.Alloc(vm.Realm.SetProto, runtime.ObjSet)
	m := runtime.NewOrderedMap()
	for _, v := range entries {
		norm := normalizeZero(v)
		m.Set(runtime.ToMapKey(norm), norm, runtime.UndefValue())
	}
	vm.Obj(id).MapData = m
	return id
}

func normalizeZero(v runtime.Value) runtime.Value {
	if v.Kind == runtime.KindNum && v.Num == 0 {
		return runtime.NumValue(0)
	}
	return v
}

func requireTable(vm *runtime.VM, this runtime.Value, kind runtime.ObjKind, method string) (*runtime.OrderedMap, error) {
	if !this.IsObj() {
		return nil, vm.TypeError("Method " + method + " called on incompatible receiver")
	}
	o := vm.Obj(this.Obj)
	if o == nil || o.Kind != kind || o.MapData == nil {
		return nil, vm.TypeError("Method " + method + " called on incompatible receiver")
	}
	return o.MapData, nil
}

// ---------- Map additions ----------

func mapGetOrInsert(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Return existing entry or insert and return the default value.
	m, err := requireTable(vm, this, runtime.ObjMap, "Map.prototype.getOrInsert")
	if err != nil {
		return runtime.UndefValue(), err
	}
	rawKey := normalizeZero(runtime.Arg(args, 0))
	k := runtime.ToMapKey(rawKey)
	if existing, ok := m.Get(k); ok {
		return existing, nil
	}
	val := runtime.Arg(args, 1)
	m.Set(k, rawKey, val)
	return val, nil
}

func mapGetOrInsertComputed(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Return existing entry or compute, insert, and return via callback(key).
	m, err := requireTable(vm, this, runtime.ObjMap, "Map.prototype.getOrInsertComputed")
	if err != nil {
		return runtime.UndefValue(), err
	}

	// Validate the callback and return the entry already stored for the key.
	cb := runtime.Arg(args, 1)
	if !isCallable(vm, cb) {
		return runtime.UndefValue(), vm.TypeError("Map.prototype.getOrInsertComputed callback must be a function")
	}
	rawKey := normalizeZero(runtime.Arg(args, 0))
	k := runtime.ToMapKey(rawKey)
	if existing, ok := m.Get(k); ok {
		return existing, nil
	}

	// Compute the value from the key, store it, and return it.
	computed, err := vm.Call(cb, runtime.UndefValue(), []runtime.Value{rawKey})
	if err != nil {
		return runtime.UndefValue(), err
	}
	m.Set(k, rawKey, computed)
	return computed, nil
}

func isCallable(vm *runtime.VM, v runtime.Value) bool {
	if !v.IsObj() {
		return false
	}
	o := vm.Obj(v.Obj)
	return o != nil && (o.Kind == runtime.ObjFunction || o.Kind == runtime.ObjBound)
}

// ---------- Map.groupBy and Object.groupBy ----------

func collectGroupPairs(vm *runtime.VM, itemsVal, cb runtime.Value, label string) ([]runtime.Value, []runtime.Value, error) {
	// Validate callback and evaluate callback(item, index) for every element.
	if !isCallable(vm, cb) {
		return nil, nil, vm.TypeError(label + " callback must be a function")
	}
	items, err := object.ArrayLike(vm, itemsVal)
	if err != nil {
		return nil, nil, err
	}
	keys := make([]runtime.Value, len(items))
	for i, item := range items {
		k, err := vm.Call(cb, runtime.UndefValue(), []runtime.Value{item, runtime.NumValue(float64(i))})
		if err != nil {
			return nil, nil, err
		}
		keys[i] = k
	}
	return keys, items, nil
}

func mapGroupBy(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Group iterable items into a Map keyed by callback results.
	keys, items, err := collectGroupPairs(vm, runtime.Arg(args, 0), runtime.Arg(args, 1), "Map.groupBy")
	if err != nil {
		return runtime.UndefValue(), err
	}
	id := NewMap(vm)
	m := vm.Obj(id).MapData
	for i, rawKey := range keys {
		norm := normalizeZero(rawKey)
		k := runtime.ToMapKey(norm)
		if existing, ok := m.Get(k); ok {
			vm.Obj(existing.Obj).ArrayItems = append(vm.Obj(existing.Obj).ArrayItems, items[i])
		} else {
			m.Set(k, norm, vm.NewArray([]runtime.Value{items[i]}))
		}
	}
	return runtime.ObjValue(id), nil
}

func objectGroupBy(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Group iterable items into a null-prototype object keyed by stringified callback results.
	keys, items, err := collectGroupPairs(vm, runtime.Arg(args, 0), runtime.Arg(args, 1), "Object.groupBy")
	if err != nil {
		return runtime.UndefValue(), err
	}
	id := vm.Alloc(0, runtime.ObjPlain)
	o := vm.Obj(id)
	for i, rawKey := range keys {
		kStr, err := runtime.StringOf(rawKey)
		if err != nil {
			return runtime.UndefValue(), err
		}
		if existing, ok := o.GetOwn(kStr); ok {
			vm.Obj(existing.Value.Obj).ArrayItems = append(vm.Obj(existing.Value.Obj).ArrayItems, items[i])
		} else {
			o.SetOwn(kStr, vm.NewArray([]runtime.Value{items[i]}), runtime.PropDefault)
		}
	}
	return runtime.ObjValue(id), nil
}

// ---------- Set composition methods ----------

type setRecord struct {
	size       float64
	isSet      bool
	table      *runtime.OrderedMap
	other      runtime.Value
	hasFn      runtime.Value
	keysFn     runtime.Value
	keysLoaded bool
	keys       []runtime.Value
}

func readSetRecord(vm *runtime.VM, other runtime.Value) (*setRecord, error) {
	// Validate the set-like object's size, has, and keys properties.
	if !other.IsObj() {
		return nil, vm.TypeError("Set composition argument must be an object")
	}
	o := vm.Obj(other.Obj)
	if o.Kind == runtime.ObjSet && o.MapData != nil {
		return &setRecord{
			size:       float64(o.MapData.Live),
			isSet:      true,
			table:      o.MapData,
			other:      other,
			keysLoaded: true,
			keys:       o.MapData.LiveKeys(),
		}, nil
	}

	// Read size, has, and keys from a generic Set-like record.
	sizeVal, err := vm.GetProp(other.Obj, "size")
	if err != nil {
		return nil, err
	}
	sizeNum, err := runtime.NumberOf(sizeVal)
	if err != nil {
		return nil, err
	}
	if math.IsNaN(sizeNum) || sizeNum < 0 {
		return nil, vm.RangeError("Set-like size must be a non-negative number")
	}

	// Validate callable has and keys methods without eagerly invoking keys().
	hasFn, err := vm.GetProp(other.Obj, "has")
	if err != nil {
		return nil, err
	}
	if !isCallable(vm, hasFn) {
		return nil, vm.TypeError("Set-like object must have a callable 'has' method")
	}
	keysFn, err := vm.GetProp(other.Obj, "keys")
	if err != nil {
		return nil, err
	}
	if !isCallable(vm, keysFn) {
		return nil, vm.TypeError("Set-like object must have a callable 'keys' method")
	}
	return &setRecord{size: runtime.ToInteger(sizeNum), other: other, hasFn: hasFn, keysFn: keysFn}, nil
}

func (rec *setRecord) readKeys(vm *runtime.VM) ([]runtime.Value, error) {
	// Lazily invoke keys() on generic Set-like records on first iteration.
	if rec.keysLoaded {
		return rec.keys, nil
	}
	keysRes, err := vm.Call(rec.keysFn, rec.other, nil)
	if err != nil {
		return nil, err
	}
	keysSlice, err := object.ArrayLike(vm, keysRes)
	if err != nil {
		return nil, err
	}
	rec.keys = keysSlice
	rec.keysLoaded = true
	return rec.keys, nil
}

func (rec *setRecord) has(vm *runtime.VM, v runtime.Value) (bool, error) {
	if rec.isSet {
		return rec.table.Has(runtime.ToMapKey(v)), nil
	}
	res, err := vm.Call(rec.hasFn, rec.other, []runtime.Value{v})
	if err != nil {
		return false, err
	}
	return res.Truthy(), nil
}

func setCompositionMethod(vm *runtime.VM, this runtime.Value, args []runtime.Value, callee runtime.Id) (runtime.Value, error) {
	// Dispatch to the requested ECMAScript Set composition operation.
	name := vm.Obj(callee).NativeData.Str
	self, err := requireTable(vm, this, runtime.ObjSet, "Set.prototype."+name)
	if err != nil {
		return runtime.UndefValue(), err
	}
	rec, err := readSetRecord(vm, runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}

	// Dispatch to the set composition algorithm selected by name.
	switch name {
	case "union":
		return setUnion(vm, self, rec)
	case "intersection":
		return setIntersection(vm, self, rec)
	case "difference":
		return setDifference(vm, self, rec)
	case "symmetricDifference":
		return setSymmetricDifference(vm, self, rec)
	case "isSubsetOf":
		return setIsSubsetOf(vm, self, rec)
	case "isSupersetOf":
		return setIsSupersetOf(vm, self, rec)
	case "isDisjointFrom":
		return setIsDisjointFrom(vm, self, rec)
	default:
		return runtime.UndefValue(), nil
	}
}

func setUnion(vm *runtime.VM, self *runtime.OrderedMap, rec *setRecord) (runtime.Value, error) {
	// Combine self's entries with all entries from rec.
	keys, err := rec.readKeys(vm)
	if err != nil {
		return runtime.UndefValue(), err
	}
	res := NewSet(vm, self.LiveKeys())
	dst := vm.Obj(res).MapData
	for _, v := range keys {
		norm := normalizeZero(v)
		dst.Set(runtime.ToMapKey(norm), norm, runtime.UndefValue())
	}
	return runtime.ObjValue(res), nil
}

func setIntersection(vm *runtime.VM, self *runtime.OrderedMap, rec *setRecord) (runtime.Value, error) {
	// Iterate over the smaller set for O(min(|A|, |B|)) work.
	res := NewSet(vm, nil)
	dst := vm.Obj(res).MapData
	if float64(self.Live) <= rec.size {
		for _, v := range self.LiveKeys() {
			found, err := rec.has(vm, v)
			if err != nil {
				return runtime.UndefValue(), err
			}
			if found {
				dst.Set(runtime.ToMapKey(v), v, runtime.UndefValue())
			}
		}
		return runtime.ObjValue(res), nil
	}
	keys, err := rec.readKeys(vm)
	if err != nil {
		return runtime.UndefValue(), err
	}
	for _, v := range keys {
		norm := normalizeZero(v)
		k := runtime.ToMapKey(norm)
		if self.Has(k) {
			dst.Set(k, norm, runtime.UndefValue())
		}
	}
	return runtime.ObjValue(res), nil
}

func setDifference(vm *runtime.VM, self *runtime.OrderedMap, rec *setRecord) (runtime.Value, error) {
	// Start from a copy of self and remove elements present in rec.
	res := NewSet(vm, self.LiveKeys())
	dst := vm.Obj(res).MapData
	if float64(self.Live) <= rec.size {
		for _, v := range self.LiveKeys() {
			found, err := rec.has(vm, v)
			if err != nil {
				return runtime.UndefValue(), err
			}
			if found {
				dst.Delete(runtime.ToMapKey(v))
			}
		}
		return runtime.ObjValue(res), nil
	}
	keys, err := rec.readKeys(vm)
	if err != nil {
		return runtime.UndefValue(), err
	}
	for _, v := range keys {
		dst.Delete(runtime.ToMapKey(normalizeZero(v)))
	}
	return runtime.ObjValue(res), nil
}

func setSymmetricDifference(vm *runtime.VM, self *runtime.OrderedMap, rec *setRecord) (runtime.Value, error) {
	// Toggle each unique element of rec against a copy of self.
	keys, err := rec.readKeys(vm)
	if err != nil {
		return runtime.UndefValue(), err
	}
	res := NewSet(vm, self.LiveKeys())
	dst := vm.Obj(res).MapData
	seenOther := make(map[runtime.MapKey]bool, len(keys))
	for _, v := range keys {
		norm := normalizeZero(v)
		k := runtime.ToMapKey(norm)
		if seenOther[k] {
			continue
		}
		seenOther[k] = true
		if self.Has(k) {
			dst.Delete(k)
		} else {
			dst.Set(k, norm, runtime.UndefValue())
		}
	}
	return runtime.ObjValue(res), nil
}

func setIsSubsetOf(vm *runtime.VM, self *runtime.OrderedMap, rec *setRecord) (runtime.Value, error) {
	if float64(self.Live) > rec.size {
		return runtime.BoolValue(false), nil
	}
	for _, v := range self.LiveKeys() {
		found, err := rec.has(vm, v)
		if err != nil {
			return runtime.UndefValue(), err
		}
		if !found {
			return runtime.BoolValue(false), nil
		}
	}
	return runtime.BoolValue(true), nil
}

func setIsSupersetOf(vm *runtime.VM, self *runtime.OrderedMap, rec *setRecord) (runtime.Value, error) {
	// Reject early when self is smaller than the other set, then check every key of the other set.
	if float64(self.Live) < rec.size {
		return runtime.BoolValue(false), nil
	}
	keys, err := rec.readKeys(vm)
	if err != nil {
		return runtime.UndefValue(), err
	}
	for _, v := range keys {
		if !self.Has(runtime.ToMapKey(normalizeZero(v))) {
			return runtime.BoolValue(false), nil
		}
	}
	return runtime.BoolValue(true), nil
}

func setIsDisjointFrom(vm *runtime.VM, self *runtime.OrderedMap, rec *setRecord) (runtime.Value, error) {
	// Check membership on the smaller side first to short-circuit quickly.
	if float64(self.Live) <= rec.size {
		for _, v := range self.LiveKeys() {
			found, err := rec.has(vm, v)
			if err != nil {
				return runtime.UndefValue(), err
			}
			if found {
				return runtime.BoolValue(false), nil
			}
		}
		return runtime.BoolValue(true), nil
	}
	keys, err := rec.readKeys(vm)
	if err != nil {
		return runtime.UndefValue(), err
	}
	for _, v := range keys {
		if self.Has(runtime.ToMapKey(normalizeZero(v))) {
			return runtime.BoolValue(false), nil
		}
	}
	return runtime.BoolValue(true), nil
}
