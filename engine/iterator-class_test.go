package engine_test

import (
	"io"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// TestIteratorSubclassAlone checks that a class extends Iterator without the
// AllowFunctionConstructors limit, which still refuses other built-ins.
func TestIteratorSubclassAlone(t *testing.T) {
	s := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: true})
	val, err := s.EvalProgram(`
		class A extends Iterator { next() { return { done: true } } } class B extends A {}
		let refused = ''; try { class C extends Map {} } catch (e) { refused = e.name }
		[new B() instanceof Iterator, new A().toArray().length, refused].join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.VM().Text(val.Str()); got != "true,0,TypeError" {
		t.Fatalf("got %s", got)
	}
}

// TestIteratorSubclassPrototype checks that an instance inherits from
// Iterator.prototype when its class has no prototype object. A program cannot
// replace a class's prototype, so the test does.
func TestIteratorSubclassPrototype(t *testing.T) {
	s := extendedSession()
	class, err := s.EvalProgram(`globalThis.A = class extends Iterator {}; A`)
	if err != nil {
		t.Fatal(err)
	}
	s.VM().Obj(class.Obj()).Props.Set(s.VM().Names.Prototype, vm.NumValue(1), 0)
	inst, err := s.EvalProgram(`new A()`)
	if err != nil {
		t.Fatal(err)
	}
	if s.VM().Obj(inst.Obj()).Proto != s.VM().Realm.IterProto {
		t.Fatal("the instance does not inherit from Iterator.prototype")
	}
}
