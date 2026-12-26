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
	{"wrapper objects", `
		const text = x => ({ toString() { churn(); return x + 1 } }), num = x => ({ valueOf() { churn(); return x } });
		class S extends String { constructor(x) { churn(); super(x); churn(); this.own = 'o' + 1 } }
		const s = new S(text('s')), o = Object('w' + 1); churn(); o.extra = 'e' + 1; churn();
		[s.valueOf(), s.length, s.own, [...new String(text('ab'))].join('/'), new Number(num(7)) + 1, o + o.extra, Object.keys(Object('k' + 1)).join('')].join()`, "s1,2,o1,a/b/1,8,w1e1,01"},
	{"new.target", `
		const target = p => Object.defineProperty(function () {}.bind(), 'prototype', { get() { churn(); return { p: p + 1 } } });
		class A { constructor() { churn(); this.t = new.target.tag + 1; churn() } }
		const sub = () => { const C = class extends A { constructor() { churn(); super(); churn() } }; C.tag = 'c' + 1; return C };
		const made = [Array, Map, Error, String, Uint8Array, function () { churn() }].map((C, i) => { const o = Reflect.construct(C, [], target('p' + i)); churn(); return o.p });
		[new (sub())().t, Reflect.construct(A, [], sub()).t, Reflect.construct(function () { churn(); return { v: new.target } }, [], target('q')).v.prototype.p, made.join('/')].join()`, "c11,c11,q1,p01/p11/p21/p31/p41/p51"},
	{"private members", `
		class P {
			#a = { v: 'a' + n }; #b = (churn(), { v: 'b' + n }); static #made = 0;
			get #g() { churn(); return { v: this.#a.v + 'g' } } set #g(x) { churn(); this.#a = x } #m(x) { churn(); return x }
			run() { churn(); [this.#a, this.#b] = [this.#b, this.#a]; this.#a.v += (churn(), 'x' + n); this.#g = { v: this.#g.v + n }; P.#made++; churn(); return this.#m({ v: this.#a.v + this.#b.v }).v + P.#made }
			static has(o) { return #a in o }
		}
		const kept = []; for (let i = 0; i < 40; i++) { const p = new P(); if (i % 13 === 0) kept.push(p) } churn();
		[...kept.map(p => p.run()), new P().run(), P.has(new P()), P.has({})].join()`, "b0x0g0a01,b0x0g0a02,b0x0g0a03,b0x0g0a04,b0x0g0a05,true,false"},
	{"proxy trap checks", `
		const err = f => { try { return f() } catch (e) { churn(); return e.name } };
		const lazy = o => Object.defineProperties({}, Object.fromEntries(Object.entries(o).map(([k, x]) => [k, { enumerable: true, get() { churn(); return typeof x === 'function' ? x() : x } }])));
		const fixed = () => Object.preventExtensions({ x: { v: 'x' + 1 }, y: 1 }), log = [];
		const described = Object.getOwnPropertyDescriptor(new Proxy({}, { getOwnPropertyDescriptor: () => lazy({ value: () => ({ v: 'd' + 1 }), configurable: true, enumerable: true, writable: true }) }), 'k'); churn();
		const proto = Object.getPrototypeOf(new Proxy({}, { getPrototypeOf() { const p = { v: 'p' + 1 }; churn(); return p } })); churn();
		Object.defineProperty(new Proxy({}, { defineProperty(t, k, d) { churn(); log.push(k, d.value.v, Object.keys(d).join('/')); return true } }), 'z' + 1, lazy({ value: () => ({ v: 'e' + 1 }), configurable: true }));
		const keys = Reflect.ownKeys(new Proxy(fixed(), { get ownKeys() { churn(); return () => { const r = ['x', 'y']; churn(); return r } } }));
		const r = Proxy.revocable({ v: 'r' + 1 }, { get(t, k) { churn(); return t[k] } }), seen = r.proxy.v; churn(); r.revoke(); churn();
		[described.value.v, proto.v, log.join(), keys.join(), seen, err(() => r.proxy.v), Array.isArray(Proxy.revocable([], {}).proxy),
			err(() => Reflect.ownKeys(new Proxy(fixed(), { ownKeys() { churn(); return ['x'] } }))), err(() => Object.isExtensible(new Proxy(fixed(), { isExtensible() { churn(); return true } }))),
			err(() => 'x' in new Proxy(fixed(), { has() { churn(); return false } })), new Proxy(fixed(), { get(t, k) { churn(); return t[k] } }).x.v].join()`,
		"d1,p1,z1,e1,value/configurable,x,y,r1,TypeError,true,TypeError,TypeError,TypeError,x1"},
	{"iterator sequences", `
		const src = (p, k) => ({ [Symbol.iterator]() { let i = 0; churn(); return { next() { churn(); const r = i < k ? { value: { v: p + i++ }, done: false } : { done: true }; churn(); return r }, return() { churn(); return {} } } } });
		const lists = function* () { yield src('a', 2); churn(); yield src('b', 3); churn() }, show = rows => { churn(); return rows.map(r => Object.values(r).map(x => x === undefined ? '-' : x.v).join('/')).join('|') };
		const opts = mode => ({ get mode() { churn(); return mode }, get padding() { churn(); return src('p', 1) } });
		const keyed = { get ['k' + 1]() { churn(); return src('k', 2) }, get ['l' + 1]() { churn(); return src('l', 1) } };
		const pads = { get mode() { churn(); return 'longest' }, get padding() { churn(); return { get l1() { churn(); return { v: 'q' + 1 } } } } };
		const it = (p, k) => Iterator.from(src(p, k)), text = { toString() { churn(); return '-' + 1 } };
		const rows = [...Iterator.zipKeyed(keyed, pads)]; churn();
		[show([...Iterator.zip(lists())]), show([...Iterator.zip(lists(), opts('longest'))]), rows.map(r => Object.keys(r).join('+')).join('|'), show(rows), show([[...Iterator.concat(src('c', 2), src('d', 1))]]),
			show([...it('e', 3).chunks(2)]), show([...it('f', 3).windows(2)]), show([[...it('g', 3).flatMap(x => { churn(); return src(x.v, 1) })]]),
			it('h', 3).reduce((a, x) => { churn(); return { v: a.v + x.v } }).v, it('i', 2).map(x => ({ toString() { churn(); return x.v } })).join(text), it('j', 2).map(x => x.v).includes('j' + 1)].join()`,
		"a0/b0|a1/b1,a0/b0|a1/b1|p0/b2,k1+l1|k1+l1,k0/l0|k1/q1,c0/c1/d0,e0/e1|e2,f0/f1|f1/f2,g00/g10/g20,h0h1h2,i0-1i1,true"},
	{"suspended iterator helpers", `
		const step = (p, k, i = 0) => () => i < k ? { value: { v: p + i++ }, done: false } : { done: true };
		const src = (p, k) => ({ [Symbol.iterator]() { const self = { get next() { return step(p, k) }, return() { out.push(this.tag); return {} } }; self.tag = 'ret' + p; return self } });
		const it = (p, k) => Iterator.from(src(p, k)), one = r => r.done ? 'end' : Object.keys(r.value).join('+') + ':' + Object.values(r.value).map(x => x.v).join('/'), out = [];
		for (const h of [
			() => Iterator.zip([src('a', 1), src('b', 2)], { mode: 'longest', padding: [{ v: 'p' + 1 }] }),
			() => Iterator.zipKeyed({ ['key' + 1]: src('c', 1), ['key' + 2]: src('d', 2) }, { mode: 'longest', padding: { ['key' + 1]: { v: 'q' + 1 } } }),
			() => Iterator.concat(src('e', 1), src('f', 1)).map(x => [x]), () => it('g', 3).chunks(2), () => it('h', 3).windows(2),
		]) { const i = h(); churn(); churn(); for (let k = 0; k < 2; k++) { const r = i.next(); churn(); churn(); out.push(one(r)) } i.return() }
		out.join()`, "0+1:a0/b0,0+1:p1/b1,retb,key1+key2:c0/d0,key1+key2:q1/d1,retd,0:e0,0:f0,retf,0+1:g0/g1,0:g2,0+1:h0/h1,0+1:h1/h2,reth"},
	{"literal prototype", `const o = { a: (churn(), { v: 'a' + 1 }), __proto__: (churn(), { v: 'p' + 1 }), b: (churn(), { v: 'b' + 1 }) }; churn(); [o.a.v, o.v, o.b.v, Object.keys(o).join('')].join()`, "a1,p1,b1,ab"},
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
