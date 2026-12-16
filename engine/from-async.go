package engine

import (
	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/vm"
)

// from-async.go ports psychoscript's Array.fromAsync (builtins/array.rs): a
// native whose call runs an async prelude function, compiled from the
// reference's source on first use. As in psychoscript, the prelude reads
// Symbol, Math, Number and Array as globals, and every failure rejects the
// returned promise.

// fromAsyncSource is psychoscript's prelude source with its $Callback and
// $Throw helpers written out; the entry returns the async function.
const fromAsyncSource = `return async function fromAsync(items, mapper = undefined, thisArg = undefined) {
  if (mapper !== undefined && typeof mapper !== "function") throw new TypeError("Array.fromAsync expects a function callback.")
  if (items === null || items === undefined) throw new TypeError("Array.fromAsync expects an iterable or array-like value.")
  let index = 0
  if (items[Symbol.asyncIterator] != null || items[Symbol.iterator] != null) {
    const result = []
    for await (const item of items) {
      $ArraySet(result, index, mapper === undefined ? item : await $Call(mapper, thisArg, item, index))
      index++
    }
    return result
  }
  const length = Math.min(Math.max(Math.trunc(+items.length) || 0, 0), Number.MAX_SAFE_INTEGER)
  const result = new Array(length)
  let item
  while (index < length) {
    item = await items[index]
    $ArraySet(result, index, mapper === undefined ? item : await $Call(mapper, thisArg, item, index))
    index++
  }
  return result
}`

// installFromAsync defines Array.fromAsync on the Array global.
func installFromAsync(v *vm.Vm) {
	if arr, ok := globalValue(v, "Array"); ok && arr.Kind == vm.KindObj {
		v.Method(arr.Obj(), "fromAsync", 1, fromAsync)
	}
}

// fromAsync calls the prelude function, compiling it into the VM on the
// first call and keeping it as the native's data, where the collector sees
// it.
func fromAsync(v *vm.Vm, this vm.Value, args []vm.Value, callee vm.Id) (vm.Value, error) {
	// Compile and append the prelude once, keeping the function it returns.
	fn := v.CalleeData(callee)
	if fn.Kind != vm.KindObj {
		atoms := compiler.NewStrings()
		prog, cerr := compiler.CompileInternal(fromAsyncSource, atoms)
		if cerr != nil {
			return vm.UndefValue(), v.ThrowTypeError("Array.fromAsync is not available.")
		}
		entry, err := AppendProgram(v, prog, atoms)
		if err != nil {
			return vm.UndefValue(), v.ThrowTypeError("Array.fromAsync is not available.")
		}
		obj := vm.NewObj(v.Realm.FunctionProto, vm.ObjClosure)
		obj.SetClosure(&vm.ClosureData{Proto: entry, Home: vm.NoID})
		r := v.Call(vm.ObjValue(v.Alloc(obj)), vm.UndefValue(), nil)
		if r.IsErr {
			return vm.UndefValue(), v.Throw(r.Err)
		}
		fn = r.Value
		v.Heap.Get(callee).Native().Data = fn
	}

	// Call it; its promise carries every failure.
	r := v.Call(fn, this, args)
	if r.IsErr {
		return vm.UndefValue(), v.Throw(r.Err)
	}
	return r.Value, nil
}
