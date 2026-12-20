package collections

import (
	"fmt"
	"math"

	"github.com/aperturerobotics/isojs/vm"
)

// setMethodNames are the seven Set composition methods, in psychoscript's
// sets.rs SET_METHODS order; a method's native data is its index here.
var setMethodNames = [...]string{
	"union",
	"intersection",
	"difference",
	"symmetricDifference",
	"isSubsetOf",
	"isSupersetOf",
	"isDisjointFrom",
}

// setupSetMethods registers the Set composition methods on Set.prototype.
func setupSetMethods(m *vm.VM) {
	sp := m.Realm.SetProto
	for i, name := range setMethodNames {
		fn := m.NativeFunction(name, 1, setMethod, vm.NumVal(float64(i)))
		m.DefineHidden(sp, m.Atoms.Intern(name), fn)
	}
}

// setLike is the record a Set method reads from its argument once, before
// it walks: the argument, its integral size, and its has and keys methods.
type setLike struct {
	other vm.Value
	size  float64
	has   vm.Value
	keys  vm.Value
}

// readSetLike reads other's size, has and keys in that order, through any
// getters, and checks them as psychoscript's set_method does.
func readSetLike(m *vm.VM, name string, other vm.Value) (*setLike, error) {
	// The argument must be an object other than a namespace.
	if other.Kind != vm.KindObj || m.Obj(other.Obj()).Kind == vm.ObjNamespace {
		return nil, m.ThrowTypeError(fmt.Sprintf("Set.%s expects a Set-like object.", name))
	}

	// The size must be a number other than NaN whose integer part is not
	// negative.
	raw, err := m.Get(other.Obj(), m.Names.Size)
	if err != nil {
		return nil, err
	}
	size, err := m.ToNumber(raw)
	if err != nil {
		return nil, err
	}
	if math.IsNaN(size) {
		return nil, m.ThrowTypeError(fmt.Sprintf("Set.%s received a Set-like object with an invalid size.", name))
	}
	size = math.Trunc(size)
	if size < 0 {
		return nil, m.ThrowRangeError(fmt.Sprintf("Set.%s received a Set-like object with a negative size.", name))
	}

	// Both has and keys are read before either is checked.
	has, err := m.Get(other.Obj(), m.Atoms.Intern("has"))
	if err != nil {
		return nil, err
	}
	keys, err := m.Get(other.Obj(), m.Atoms.Intern("keys"))
	if err != nil {
		return nil, err
	}
	if !m.IsCallable(has) || !m.IsCallable(keys) {
		return nil, m.ThrowTypeError(fmt.Sprintf("Set.%s expects callable 'has' and 'keys' methods.", name))
	}
	return &setLike{other: other, size: size, has: has, keys: keys}, nil
}

// newSetOf allocates a Set holding tbl's entries.
func newSetOf(m *vm.VM, tbl *vm.OrderedMap) (vm.ID, *vm.OrderedMap) {
	return m.Alloc(vm.Obj{Proto: m.Realm.SetProto, Kind: vm.ObjSet, Payload: tbl}), tbl
}

// setMethod is Set.prototype.{union, intersection, difference,
// symmetricDifference, isSubsetOf, isSupersetOf, isDisjointFrom}, as
// psychoscript's set_method runs them. The methods that build a Set return
// it; the predicates return whether no item decided them false.
//
// With a Set-like argument at least as large as the receiver, intersection,
// difference and isDisjointFrom ask its has about each own item, and
// isSubsetOf always does; every other case walks the argument's keys().
func setMethod(m *vm.VM, this vm.Value, args []vm.Value, callee vm.ID) (vm.Value, error) {
	// The receiver must be a Set and the argument Set-like.
	name := setMethodNames[int(m.CalleeData(callee).Num)]
	_, self, err := requireTable(m, this, true, name)
	if err != nil {
		return vm.Undef(), err
	}
	rec, err := readSetLike(m, name, vm.Arg(args, 0))
	if err != nil {
		return vm.Undef(), err
	}

	// A size comparison alone decides the two inclusion predicates false.
	own := float64(self.Len())
	if (name == "isSubsetOf" && own > rec.size) || (name == "isSupersetOf" && own < rec.size) {
		return vm.BoolVal(false), nil
	}

	// The methods that build a Set start from an empty one or a copy of
	// the receiver's live entries, indexed once from their stored hashes.
	var res *vm.OrderedMap
	result := vm.BoolVal(true)
	switch name {
	case "intersection":
		id, tbl := newSetOf(m, &vm.OrderedMap{})
		result, res = vm.ObjVal(id), tbl
	case "union", "difference", "symmetricDifference":
		id, tbl := newSetOf(m, self.CloneLive())
		result, res = vm.ObjVal(id), tbl
	}

	// Ask has about each own item, or else walk the argument's keys.
	asks := name == "isSubsetOf" ||
		((name == "intersection" || name == "difference" || name == "isDisjointFrom") && own <= rec.size)
	if asks {
		return askEach(m, name, self, res, rec, result)
	}
	return walkKeys(m, name, self, res, rec, result)
}

// askEach calls rec.has about each own item. difference walks the copy it
// deletes from, so an item deleted by an earlier has is not asked about.
// Deletion leaves tombstones, so the cursor stays valid.
func askEach(m *vm.VM, name string, self, res *vm.OrderedMap, rec *setLike, result vm.Value) (vm.Value, error) {
	walk := self
	if name == "difference" {
		walk = res
	}
	pos := 0
	for {
		item, _, ok := walk.NextEntry(&pos)
		if !ok {
			return result, nil
		}
		r, err := m.Invoke(rec.has, rec.other, []vm.Value{item})
		if err != nil {
			return vm.Undef(), err
		}
		found := m.Truthy(r)
		switch name {
		case "intersection":
			if found {
				res.Set(m.MapKey(item), item, vm.Undef())
			}
		case "difference":
			if found {
				res.Delete(m.MapKey(item))
			}
		default:
			// isSubsetOf is false at an item has denies; isDisjointFrom
			// at one has confirms.
			if found == (name == "isDisjointFrom") {
				return vm.BoolVal(false), nil
			}
		}
	}
}

// walkKeys steps the iterator rec.keys() returns and applies each key. An
// array from keys() is stepped as its values iterator. The predicates close
// the iterator when a key decides them false.
func walkKeys(m *vm.VM, name string, self, res *vm.OrderedMap, rec *setLike, result vm.Value) (vm.Value, error) {
	// Call keys on the argument; it must give an object.
	iter, err := m.Invoke(rec.keys, rec.other, nil)
	if err != nil {
		return vm.Undef(), err
	}
	if iter.Kind != vm.KindObj {
		return vm.Undef(), m.ThrowTypeError(fmt.Sprintf("Set.%s expects 'keys' to return an iterator object.", name))
	}

	// next is read once, before the first step.
	var next vm.Value
	kind := m.Obj(iter.Obj()).Kind
	isArray := kind == vm.ObjArray
	if isArray {
		iter = m.NewExoticIter(iter.Obj(), vm.IterValues)
	} else {
		next, err = m.Get(iter.Obj(), m.Names.Next)
		if err != nil {
			return vm.Undef(), err
		}
		if !m.IsCallable(next) {
			return vm.Undef(), m.ThrowTypeError("The called value is not a function.")
		}
	}

	// A Map or Set iterator whose next is the built-in one steps in Go, as
	// the call would, without the result object.
	builtin := kind == vm.ObjMapIter && next.Kind == vm.KindObj && next.Obj() == m.Realm.IterNext

	// Apply each key until the iterator is done or a key decides.
	for {
		item, ok, err := stepKeys(m, iter, next, isArray, builtin)
		if err != nil || !ok {
			return result, err
		}

		// A key of -0 is the key +0, as the Set constructor stores it.
		if item.Kind == vm.KindNum && item.Num == 0 {
			item = vm.NumVal(0)
		}
		key := m.MapKey(item)
		found := self.Has(key)
		switch name {
		case "union":
			res.Set(key, item, vm.Undef())
		case "intersection":
			if found {
				res.Set(key, item, vm.Undef())
			}
		case "difference":
			res.Delete(key)
		case "symmetricDifference":
			if found {
				res.Delete(key)
			} else {
				res.Set(key, item, vm.Undef())
			}
		default:
			// isSupersetOf is false at a key the receiver lacks;
			// isDisjointFrom at one it holds.
			if found == (name == "isDisjointFrom") {
				return vm.BoolVal(false), closeKeys(m, iter)
			}
		}
	}
}

// stepKeys returns the next key of iter, or ok false once it is done.
// builtin says iter is a Map or Set iterator whose next is the built-in
// one, which steps in Go inside the frame the call would open; at the
// native depth limit the call runs and throws as before.
func stepKeys(m *vm.VM, iter, next vm.Value, isArray, builtin bool) (vm.Value, bool, error) {
	// An array's values iterator steps without program code.
	if isArray {
		item, ok := m.StepExoticIter(iter.Obj())
		return item, ok, nil
	}

	// A built-in Map or Set iterator steps without the result object.
	if builtin && m.EnterUncounted() {
		item, ok := m.StepMapIter(iter.Obj())
		m.LeaveUncounted()
		return item, ok, nil
	}
	r, err := m.Invoke(next, iter, nil)
	if err != nil {
		return vm.Undef(), false, err
	}
	if r.Kind != vm.KindObj {
		return vm.Undef(), false, m.ThrowTypeError("Iterator next() result must be an object.")
	}
	done, err := m.Get(r.Obj(), m.Names.Done)
	if err != nil || m.Truthy(done) {
		return vm.Undef(), false, err
	}
	item, err := m.Get(r.Obj(), m.Names.Value)
	return item, err == nil, err
}

// closeKeys closes the keys iterator after a predicate was decided early,
// as psychoscript's close_keys does: a suspended generator finishes as a
// return at its yield would, the built-in iterators need no closing, and
// any other iterator's return, when present, is called and must give an
// object.
func closeKeys(m *vm.VM, iter vm.Value) error {
	// The kinds without program code to run need no return call.
	o := m.Obj(iter.Obj())
	switch o.Kind {
	case vm.ObjGenerator:
		if o.Gen() == nil || o.Gen().Status != vm.GenSuspended {
			return nil
		}
		if _, _, thrown := m.ResumeGenerator(iter.Obj(), 1, vm.Undef()); thrown != nil {
			return m.Throw(*thrown)
		}
		return nil
	case vm.ObjExoticIter, vm.ObjMapIter:
		return nil
	}

	// Any other iterator closes through its own return.
	f, err := m.Get(iter.Obj(), m.Names.Return)
	if err != nil || f.IsNullish() {
		return err
	}
	if !m.IsCallable(f) {
		return m.ThrowTypeError("Iterator return must be a function.")
	}
	r, err := m.Invoke(f, iter, nil)
	if err != nil {
		return err
	}
	if r.Kind != vm.KindObj {
		return m.ThrowTypeError("Iterator return() result must be an object.")
	}
	return nil
}
