package engine_test

import (
	"io"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// collectPrelude awaits, so that what follows runs in a coroutine the drive
// loop resumes at native depth zero. churn allocates past the stress gap over
// many back edges, so a collection runs inside it if one may, and virtual
// makes a Proxy that nothing but the operation on it refers to.
const collectPrelude = `
	await null;
	const churn = () => { let t; for (let i = 0; i < 3000; i++) t = { i, s: 'churn' + i }; return t };
	let n = 0;
	const virtual = () => new Proxy({ tag: 't' + n }, {
		ownKeys() { const keys = ['a' + ++n, 'b' + n, 'c' + n]; churn(); return keys },
		getOwnPropertyDescriptor(t, k) { churn(); return { value: 'v' + k, enumerable: true, configurable: true } },
		get(t, k) { churn(); return k === 'toJSON' ? undefined : { of: 'got' + String(k) } },
		has(t, k) { churn(); return k === 'yes' },
		set(t, k, v) { t = k = v = null; churn(); return true },
		deleteProperty() { churn(); return true },
	});
`

// collectCases hold values only in the Go locals of an instruction while it
// calls the program back.
var collectCases = []struct{ name, src, want string }{
	{"proxy for in", `const out = []; for (const k in virtual()) { churn(); out.push(k) } out.join()`, "a1,b1,c1"},
	{"proxy as a prototype in for in", `const o = Object.create(virtual(), { ['own' + 0]: { value: 1, enumerable: true } }); const out = []; for (const k in o) { churn(); out.push(k) } out.join()`, "own0,a1,b1,c1"},
	{"proxy spread", `const o = { ...virtual() }; churn(); JSON.stringify(o)`, `{"a1":{"of":"gota1"},"b1":{"of":"gotb1"},"c1":{"of":"gotc1"}}`},
	{"proxy rest", `const { a1, ...r } = virtual(); churn(); JSON.stringify([a1, r])`, `[{"of":"gota1"},{"b1":{"of":"gotb1"},"c1":{"of":"gotc1"}}]`},
	{"proxy write", `const o = (virtual().x = { fresh: 'f' + 1 }); churn(); o.fresh`, "f1"},
	{"proxy computed write", `const o = (virtual()['x' + 1] = { fresh: 'f' + 1 }); churn(); o.fresh`, "f1"},
	{"proxy in and delete", `[('y' + 'es') in virtual(), delete virtual()['z' + n], 'no' in virtual()].join()`, "true,true,false"},
	{"proxy write to a target setter", `const o = (new Proxy({ set x(v) { v = null; churn() } }, {}).x = { fresh: 'f' + 1 }); churn(); o.fresh`, "f1"},
	{"proxy call and construct", `
		class A { constructor(x) { churn(); this.x = x } }
		const F = () => new Proxy(A, {}), T = () => new Proxy(A, { construct(C, args) { churn(); return new C(args[0]) } });
		const f = () => new Proxy(function (x) { churn(); return x }, {}), t = () => new Proxy(function () {}, { apply(g, self, args) { churn(); return args[0] } });
		[new (F())({ v: 'a' + 1 }).x.v, new (T())({ v: 'b' + 1 }).x.v, f()({ v: 'c' + 1 }).v, t()({ v: 'd' + 1 }).v].join()`, "a1,b1,c1,d1"},
	{"proxy JSON", `JSON.stringify([virtual()])`, `[{"a1":{"of":"gota1"},"b1":{"of":"gotb1"},"c1":{"of":"gotc1"}}]`},
	{"reflect set on a fresh receiver", `
		const r = {}; const recv = () => new Proxy(r, { getOwnPropertyDescriptor() { churn(); return undefined } });
		Reflect.set(new Proxy({}, {}), 'k' + 1, { v: 'r' + 1 }, recv()); churn(); r.k1.v`, "r1"},
	{"array slice after a sweep", `churn(); churn(); [[1, 2, 3].slice(1), Array.prototype.slice.call(new Uint8Array([4, 5, 6]), 1)].join('|')`, "2,3|5,6"},
	{"plain setter", `const o = ({ set x1(v) { v = null; churn() } })['x' + 1] = { fresh: 'f' + 1 }; churn(); o.fresh`, "f1"},
	{"plain spread with getters", `const o = { ...{ get a() { churn(); return { v: 'a' + 1 } }, get b() { churn(); return { v: 'b' + 1 } } } }; churn(); JSON.stringify(o)`, `{"a":{"v":"a1"},"b":{"v":"b1"}}`},
	{"iterator spread", `
		const make = () => ({ [Symbol.iterator]() { let i = 0; churn(); return { next() { const r = i < 3 ? { value: { v: 'i' + i++ }, done: false } : { done: true }; churn(); return r } } } });
		const [first, ...rest] = make(); JSON.stringify([[...make()], first, rest])`, `[[{"v":"i0"},{"v":"i1"},{"v":"i2"}],{"v":"i0"},[{"v":"i1"},{"v":"i2"}]]`},
	{"operands", `
		const num = x => ({ valueOf() { churn(); return x } }), text = x => ({ toString() { churn(); return x + 1 } });
		const C = class {}.bind(); Object.defineProperty(C, 'prototype', { get() { churn(); return Object.prototype } });
		[num(2) * num(3), text('a') + text('b'), ({}) instanceof C, num(1) < num(2)].join()`, "6,a1b1,true,true"},
	{"typed array statics on a subclass", `
		class Mine extends Uint16Array { constructor(n) { churn(); super(n); this.tag = 'm' + n; churn() } }
		const iter = () => ({ [Symbol.iterator]() { let i = 0; churn(); return { next() { churn(); return i < 3 ? { value: 'x'.length + i++, done: false } : { done: true } } } } });
		const like = () => ({ get length() { churn(); return 2 }, get 0() { churn(); return '4' + n }, get 1() { churn(); return '5' + n } });
		const a = Mine.from(iter(), x => { churn(); return '1' + x }), b = Mine.from(like(), x => { churn(); return x + '1' }), c = Mine.of('6' + n, '7' + n);
		churn(); [a.join('/'), a.tag, b.join('/'), b.tag, c.join('/'), c.tag].join()`, "11/12/13,m3,401/501,m2,60/70,m2"},
	{"typed array statics without the constructors", `
		const T = Object.getPrototypeOf(Uint8Array), of = T.of; delete Uint8Array.prototype.constructor; delete globalThis.Uint8Array;
		churn(); churn(); const fresh = []; for (let i = 0; i < 50; i++) fresh.push(function () { return new Int8Array(1) });
		[fresh.every(f => of.call(f, 200)[0] === -56), of.call(Int16Array, 200)[0]].join()`, "true,200"},
}

// TestCollectDuringCalls runs each case with a collection in ruin mode at
// every safe point that allocated, so a value the VM holds only in a Go local
// while the program runs shows as a wrong result.
func TestCollectDuringCalls(t *testing.T) {
	for _, c := range collectCases {
		t.Run(strings.ReplaceAll(c.name, " ", "-"), func(t *testing.T) {
			// Stress a session with the ES6 extensions.
			s := engine.NewSessionWithConfig(engine.SessionConfig{
				Stdout: io.Discard, DefineGlobalThis: true,
				Limits: vm.Limits{Collect: true, AllowFunctionConstructors: true},
			})
			s.VM().StressCollect(true)

			// The result must be right, and the collector must have run.
			val, err := s.EvalProgram(collectPrelude + c.src)
			if err != nil {
				t.Fatal(err)
			}
			if got := s.VM().Text(val.Str()); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
			if runs, err := s.VM().CollectStats(); err != nil || runs == 0 {
				t.Errorf("%d collections, %v", runs, err)
			}
		})
	}
}
