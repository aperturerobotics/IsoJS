package bytes

import "github.com/aperturerobotics/isojs/vm"

// receiverRule names which views a typed array prototype method accepts on
// a kind other than Uint8Array, as psychoscript's typed.rs does.
type receiverRule uint8

const (
	// anyView is psychoscript's this_typed: any view but an ArrayBuffer,
	// with errors naming the method's own kind.
	anyView receiverRule = iota
	// elementView is psychoscript's this_elements: a typed array of any
	// element kind, with errors naming %TypedArray%.
	elementView
)

// elemFn is a typed array prototype method bound to the kind e whose
// prototype holds it.
type elemFn func(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error)

// bindElem binds f to kind e's prototype.
//
//go:noinline
func bindElem(e Elem, f elemFn) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return f(m, e, this, args)
	}
}

// receiver checks the receiver of method name on kind e's prototype and
// returns its view and the label callback errors name. Uint8Array's own
// methods take only a Uint8Array and are labeled Uint8Array (psychoscript's
// this_bytes). Every other kind's methods follow rule: anyView is labeled
// with the kind's name, elementView with TypedArray.
func receiver(m *vm.VM, e Elem, this vm.Value, name string, rule receiverRule) (Bytes, string, error) {
	b, ok := AsBytes(m, this)
	switch {
	case e == ElemU8:
		if ok && b.Elem == ElemU8 {
			return b, "Uint8Array", nil
		}
		return Bytes{}, "", m.ThrowIncompatible("Uint8Array.prototype."+name, this)
	case rule == anyView:
		if ok && b.Elem != ElemArrayBuffer {
			return b, e.Name(), nil
		}
		return Bytes{}, "", m.ThrowIncompatible(e.Name()+".prototype."+name, this)
	default:
		if ok && b.Elem.HasElements() {
			return b, "TypedArray", nil
		}
		return Bytes{}, "", m.ThrowIncompatible("%TypedArray%.prototype."+name, this)
	}
}
