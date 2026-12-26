package engine_test

import (
	"io"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// TestPrivateMembers runs private members and static blocks in a session with
// standard JavaScript, each case returning true.
func TestPrivateMembers(t *testing.T) {
	cases := map[string]string{
		"fields": `class A { #x = 1; #y; get() { return [this.#x, this.#y] } set(v) { this.#x = v; this.#x += 2; return this.#x++ + --this.#x } }
			const a = new A(), b = new A(); return a.set(5) === 14 && a.get()[0] === 7 && b.get()[0] === 1 && a.get()[1] === undefined`,
		"logical": `class A { #x = null; #n = 0; f() { this.#x ??= 4; this.#x ||= 5; this.#x &&= 6; return this.#x } g() { [this.#x, ...this.#n] = [1, 2, 3]; ({ a: this.#x } = { a: 9 }); return this.#x + this.#n.length } }
			const a = new A(); return a.f() === 6 && a.g() === 11`,
		"methods": `class A { #m(x) { return x + this.k } k = 2; f() { return this.#m(3) + this.#m` + "``" + `.length } static #s() { return this === A } static t() { return A.#s() } same(o) { return this.#m === o.#m } name() { return this.#m.name } }
			return new A().f() === 6 && A.t() && new A().same(new A()) && new A().name() === "#m"`,
		"accessors": `class A { #v = 1; get #x() { return this.#v } set #x(v) { this.#v = v * 2 } f() { this.#x = 4; this.#x++; return this.#x } }
			return new A().f() === 18`,
		"brand": `class A { #x; static has(o) { return #x in o } static read(o) { return o.#x } static write(o) { o.#x = 1 } }
			const fails = (f, m) => { try { f(); return false } catch (e) { return e instanceof TypeError && e.message.includes(m) } }
			return A.has(new A()) && !A.has({}) && fails(() => A.read({}), "#x") && fails(() => A.read(1), "#x") && fails(() => A.write({}), "#x") && fails(() => A.has(1), "'in'")`,
		"readonly": `class A { #m() {} get #g() { return 1 } set #s(v) {} a() { this.#m = 1 } b() { this.#g = 1 } c() { return this.#s } }
			const fails = (f) => { try { f(); return false } catch (e) { return e instanceof TypeError } }
			const a = new A(); return fails(() => a.a()) && fails(() => a.b()) && fails(() => a.c())`,
		"twice": `class B { constructor(o) { return o } } class C extends B { #x = 1; static get(o) { return o.#x } }
			const o = {}; new C(o); let threw = false; try { new C(o) } catch (e) { threw = e instanceof TypeError } return C.get(o) === 1 && threw`,
		"each evaluation": `const make = () => class { #x = 1; static has(o) { return #x in o } }
			const A = make(), B = make(); return A.has(new A()) && !A.has(new B())`,
		"loop": `const cs = []; for (let i = 0; i < 3; i++) cs.push(class { #x = i; static get(o) { return o.#x } })
			return cs.every((C, i) => C.get(new C()) === i)`,
		"nested": `class A { #x = 1; f() { const o = this; class B { #x = 2; #y = 3; g() { return this.#x + this.#y } } class D { g() { return o.#x } } return [new B().g(), new D().g()] } }
			return new A().f().join() === "5,1"`,
		"hidden": `class A { #x = 1; y = 2; #m() {} f() { return this.#x } } const a = Object.freeze(new A())
			return Object.keys(a).join() === "y" && Reflect.ownKeys(a).length === 1 && JSON.stringify(a) === '{"y":2}' && a.f() === 1 && ({ ...a }).f === undefined`,
		"frozen write": `class A { #x = 1; f() { return ++this.#x } } return Object.freeze(new A()).f() === 2`,
		"optional": `class A { #x = { y: () => 3 }; #m() { return 4 } static f(o) { return o?.#x.y() } static g(o) { return o?.#m() } }
			return A.f(null) === undefined && A.f(new A()) === 3 && A.g(undefined) === undefined && A.g(new A()) === 4`,
		"static": `const log = []; class A { static #n = 1; static a = log.push("a"); static { log.push("b"); const z = this.#n; this.#n = z + 1; var v = 1; function h() { return 2 } log.push(h() + v) } static c = log.push(A.#n) }
			return log.join() === "a,b,3,2"`,
		"block first": `class A { static { this.x = super.toString === Function.prototype.toString } } return A.x`,
		"arrow":       `class A { #x = 1; f = () => this.#x; static g = async (o) => { await null; return o.#x } } return new A().f() === 1 && (await A.g(new A())) === 1`,
		"generator":   `class A { *#g() { yield 1; yield this.k } k = 2; f() { return [...this.#g()] } } return new A().f().join() === "1,2"`,
		"accessor calls": `class A { get #f() { return function (x) { return this.k + x } } k = 5; get #bad() { throw new RangeError('no') } f() { return this.#f(2) + this.#f` + "``" + `.length }
				g(o) { return o.#f(1) } h() { try { this.#bad } catch (e) { return e.name } } }
			const a = new A(); return a.f() === 8 && a.g(a) === 6 && a.h() === "RangeError"`,
		"hot loop": `class A { #n = 0; #a = [1, 2, 3]; static #s = 0; sum(k) { for (let i = 0; i < k; i++) { this.#n += this.#a[i % 3]; A.#s = this.#n } return this.#n }
				static last() { return A.#s } static miss(o) { let n = 0; try { for (let i = 0; i < 9; i++) { n = i; (i < 5 ? new A() : o).#n = i } } catch (e) { return n + e.name } } }
			return new A().sum(3000) === 6000 && A.last() === 6000 && A.miss({}) === "5TypeError"`,
		"targets": `class A { #x; #y; constructor(v) { [this.#x, { y: this.#y }] = v } swap(o) { [o.#x, this.#x] = [this.#x, o.#x]; for (o.#y of [7, 8]); return [this.#x, o.#x, o.#y--, o.#y, --this.#y, this.#x ||= 3].join() } }
			return new A([1, { y: 2 }]).swap(new A([4, { y: 5 }])) === "4,1,8,7,1,4"`,
		"same function": `class A { #x = 1; static r = [A.prototype].map((p) => #x in p).join(); [(() => 'k')()] = 2; static n = new A().#x } return A.r === "false" && A.n === 1`,
		"collected": `class N { #next; #v; constructor(n, v) { this.#next = n; this.#v = v } static sum(n) { let s = 0; for (; n; n = n.#next) s += n.#v; return s } }
			let s = 0; for (let r = 0; r < 20; r++) { let head = null; for (let i = 0; i < 20000; i++) head = new N(head, 1); s += N.sum(head) } return s === 400000`,
	}
	for name, code := range cases {
		t.Run(name, func(t *testing.T) {
			val, err := pluginSession().EvalProgram(code)
			if err != nil {
				t.Fatal(err)
			}
			if !val.Bool {
				t.Fatalf("got %v", val)
			}
		})
	}
}

// TestPrivateMembersPersist reads and writes private members in a later turn
// and after a snapshot is restored.
func TestPrivateMembersPersist(t *testing.T) {
	s := pluginSession()
	if _, err := s.Eval("class A { #x = 1; #m() { return 10 } f() { return this.#m() + this.#x++ } }; const a = new A(); a.f()"); err != nil {
		t.Fatal(err)
	}
	blob, err := s.VM().SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.VM().RestoreSnapshot(blob, nil); err != nil {
		t.Fatal(err)
	}
	if val, err := s.Eval("a.f()"); err != nil || val.Num != 12 {
		t.Fatalf("got %v, %v, want 12", val, err)
	}
}

// TestPrivateMembersRefused checks that a session without standard JavaScript
// refuses private members and static blocks, as psychoscript does.
func TestPrivateMembersRefused(t *testing.T) {
	for _, code := range []string{"class A { #x }", "class A { static { } }"} {
		_, err := engine.NewSession(io.Discard).Eval(code)
		if err == nil || !strings.Contains(err.Error(), "not supported") {
			t.Fatalf("%s: got %v", code, err)
		}
	}
}

// TestPrivateMemberOnPrimitive checks that a private member is refused on the
// primitive a native parent constructor gives super().
func TestPrivateMemberOnPrimitive(t *testing.T) {
	s := extendedSession()
	f := s.RegisterNative("Prim", func(*vm.Vm, vm.Value, []vm.Value) vm.Res { return vm.Ok(vm.NumValue(1 << 40)) })
	s.VM().Obj(f.Obj()).Flags |= vm.FlagConstructor
	s.SetGlobal("Prim", f)
	for _, member := range []string{"#x = 1", "#m() {}", "get #g() { return 1 }"} {
		val, err := s.EvalProgram(`(() => { try { new (class extends Prim { ` + member + ` })(); return 'no error' } catch (e) { return e.name } })()`)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.VM().Text(val.Str()); got != "TypeError" {
			t.Errorf("%s: got %s", member, got)
		}
	}
}
