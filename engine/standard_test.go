package engine_test

import (
	"io"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// standardCases are programs over the built-ins a DefineGlobalThis session
// brings up to the language standard. Each completes with a string, checked
// against what a standard JavaScript engine gives.
var standardCases = []struct{ name, src, want string }{
	{"typed arrays share a parent", `
		const T = Object.getPrototypeOf(Uint8Array), P = T.prototype;
		const err = f => { try { f(); return 'no error' } catch (e) { return e.name } };
		[T.name, T === Object.getPrototypeOf(Float64Array), Object.getPrototypeOf(Int8Array.prototype) === P, P.constructor === T,
			new Uint8Array(1) instanceof T, err(() => T()), err(() => new T(1)), Object.getOwnPropertyNames(Int16Array.prototype).sort().join('/'),
			'from' in Uint8Array, Object.hasOwn(Uint8Array, 'from'), Object.hasOwn(Uint8Array.prototype, 'toHex')].join()`,
		"TypedArray,true,true,true,true,TypeError,TypeError,BYTES_PER_ELEMENT/constructor,true,false,true"},
	{"the parent's accessors serve every kind", `
		const P = Object.getPrototypeOf(Uint8Array.prototype);
		const get = k => Object.getOwnPropertyDescriptor(P, k).get; const err = f => { try { f(); return 'no error' } catch (e) { return e.name } };
		const f = new Float32Array(new ArrayBuffer(16), 4, 2);
		[get('length').call(f), get('byteLength').call(f), get('byteOffset').call(f), get('buffer').call(f) === f.buffer, f.length, f.byteLength,
			err(() => P.length), err(() => get('byteLength').call(new DataView(f.buffer))), err(() => get('length').call([]))].join()`,
		"2,8,4,true,2,8,TypeError,TypeError,TypeError"},
	{"a typed array names its kind", `
		const get = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(Uint8Array.prototype), Symbol.toStringTag).get;
		[new Uint8Array(1)[Symbol.toStringTag], new BigInt64Array(1)[Symbol.toStringTag], get.call([]), get.call(3), Object.prototype.toString.call(new Int8Array(1))].join()`,
		"Uint8Array,BigInt64Array,,,[object Int8Array]"},
	{"the parent's methods run as the receiver's kind", `
		const P = Object.getPrototypeOf(Uint8Array.prototype); const err = f => { try { f(); return 'no error' } catch (e) { return e.name } };
		const s = P.slice.call(new Int16Array([1, -2, 3]), 1), m = P.map.call(new Uint8Array([200, 100]), x => x * 2);
		[s.constructor.name, s.join('/'), m.join('/'), P.values === P[Symbol.iterator], [...new Uint32Array([7, 8])].join('/'), P.at.call(new BigUint64Array([5n]), 0),
			err(() => P.fill.call([], 1)), err(() => P.fill.call(new ArrayBuffer(1), 1)), err(() => P.fill.call(1, 1))].join()`,
		"Int16Array,-2/3,144/200,true,7/8,5,TypeError,TypeError,TypeError"},
	{"the parent's statics build the kind they are called on", `
		const T = Object.getPrototypeOf(Uint8Array); const err = f => { try { f(); return 'no error' } catch (e) { return e.name } };
		class Mine extends Uint16Array {}
		[Uint8Array.from([1, 2], x => x + 1).join('/'), Float64Array.of(1.5).constructor.name, T.from.call(Int8Array, [300]).join(), Mine.of(1, 2).length,
			err(() => T.from([1])), err(() => T.of.call(Array, 1)), err(() => T.of.call(undefined, 1))].join()`,
		"2/3,Float64Array,44,2,TypeError,TypeError,TypeError"},
	{"the statics know a kind without its constructor property", `
		const T = Object.getPrototypeOf(Uint8Array); const out = [];
		const run = () => out.push(Uint8Array.from([1, 2]).join('/'), Uint8Array.of(3).length, T.from.call(Int16Array, [-1])[0], T.of.call(Float64Array, 1.5)[0]);
		delete Uint8Array.prototype.constructor; run();
		Uint8Array.prototype.constructor = null; run();
		Object.defineProperty(Uint8Array.prototype, 'constructor', { get() { throw new Error('read') }, configurable: true }); run();
		Object.defineProperty(Uint8Array.prototype, 'constructor', { value: Int8Array }); run();
		out.push(Uint8Array.of(200)[0], Int8Array.of(200)[0]);
		out.join()`,
		"1/2,1,-1,1.5,1/2,1,-1,1.5,1/2,1,-1,1.5,1/2,1,-1,1.5,200,-56"},
	{"the statics construct their receiver", `
		const T = Object.getPrototypeOf(Uint8Array); const err = f => { try { f(); return 'no error' } catch (e) { return e.name } };
		class Mine extends Uint16Array { twice() { return this.map(x => x * 2) } }
		class Deep extends Mine { constructor(n) { super(n); this.n = n } }
		const a = Mine.from([1, 2]), b = Deep.of(5, 6, 7), log = [];
		const c = Deep.from({ get length() { log.push('length'); return 2 }, get 0() { log.push('0'); return 8 }, get 1() { log.push('1'); return 9 } }, function (x, i) { log.push('map' + i); return x + this.add }, { add: 1 });
		const other = new Int8Array(3), Custom = function (n) { log.push('new' + n); return other };
		[a instanceof Mine, a.twice().join('/'), a.constructor === Mine, b instanceof Deep, b.n, b.join('/'), c instanceof Deep, c.join('/'),
			T.of.call(Custom, 1, 300) === other, other.join('/'), T.from.call(Custom, new Set([4])) === other, other[0], Mine.from('12').join('/'), Mine.from(7).length,
			err(() => T.of.call(Custom, 1, 2, 3, 4)), err(() => T.from.call(function () { return [] }, [1])), err(() => T.from.call(() => other, [1])),
			err(() => T.of.call({}, 1)), err(() => Mine.from(null)), err(() => Mine.from([1], 1)), log.join('/')].join()`,
		"true,2/4,true,true,3,5/6/7,true,9/10,true,1/44/0,true,4,1/2,0,TypeError,TypeError,TypeError,TypeError,TypeError,TypeError,length/0/map0/1/map1/new2/new1/new4"},
	{"from passes on what its source and constructor throw", `
		const T = Object.getPrototypeOf(Uint8Array); const err = f => { try { f(); return 'no error' } catch (e) { return e.message } };
		class Mine extends Uint8Array {} const boom = s => { throw new Error(s) }; let made = 0;
		class Counted extends Uint8Array { constructor(n) { super(n); made++ } }
		[err(() => Mine.from({ get length() { boom('length') } })), err(() => Mine.from({ length: { valueOf() { boom('valueOf') } } })), err(() => Mine.from({ length: 1, get 0() { boom('index') } })),
			err(() => Counted.from({ [Symbol.iterator]() { return { next() { boom('next') } } } })), made, err(() => Mine.from([1], () => boom('map'))),
			err(() => T.of.call(class { constructor() { boom('new') } }, 1))].join()`,
		"length,valueOf,index,next,0,map,new"},
	{"primitives have wrapper objects", `
		const s = new String('abc'), n = new Number(5), b = Object(true), sym = Object(Symbol.iterator), big = Object(7n);
		const err = f => { try { f(); return 'no error' } catch (e) { return e.name } };
		[typeof s, s instanceof String, s.length, s[1], s + 'd', n + 1, typeof b, b.valueOf(), sym.valueOf() === Symbol.iterator, big + 1n, Object(s) === s,
			Object.keys(s).join('/'), Object.getOwnPropertyNames(s).join('/'), 1 in s, 3 in s, err(() => { 'use strict'; s[0] = 'z' }), err(() => { delete s.length }),
			JSON.stringify([s, n, b]), Object.prototype.toString.call(n), Object.prototype.toString.call(s), new Boolean(false) ? 'truthy' : 'falsy',
			String.prototype.valueOf() === '', Number.prototype.valueOf(), Boolean.prototype.valueOf(), err(() => Number.prototype.valueOf.call(s))].join()`,
		"object,true,3,b,abcd,6,object,true,true,8,true,0/1/2,0/1/2/length,true,false,TypeError,TypeError,[\"abc\",5,true],[object Number],[object String],truthy,true,0,false,TypeError"},
	{"new.target names the constructor called", `
		function F() { this.t = new.target; this.arrow = (() => new.target)() }
		class A { constructor() { this.t = new.target } static s = new.target; f = new.target } class B extends A { constructor() { super(); this.own = new.target } }
		function plain() { return new.target } const G = F.bind(null), b = new B(), f = new F();
		[f.t === F, f.arrow === F, plain(), new A().t === A, b.t === B, b.own === B, A.s, b.f, new G().t === F, { m() { return new.target } }.m()].join()`,
		"true,true,,true,true,true,,,true,"},
	{"Reflect.construct takes a new target", `
		function T() {} T.prototype = { mark: 'T' }; class A { constructor() { this.t = new.target } } const err = f => { try { f(); return 'no error' } catch (e) { return e.name } };
		const a = Reflect.construct(A, [], T), l = Reflect.construct(Array, [1, 2], T), d = Reflect.construct(Object, [{ kept: 1 }], T); T.prototype = 3;
		const p = new Proxy(A, { construct(t, args, nt) { return { same: nt === T } } });
		[a.t === T, a.mark, Array.isArray(l), l.length, l.mark, d.mark, d.kept, Object.getPrototypeOf(Reflect.construct(Map, [], T)) === Map.prototype,
			Reflect.construct(p, [], T).same, err(() => Reflect.construct(A, [], () => 1)), err(() => Reflect.construct(parseInt, []))].join()`,
		"true,T,true,2,T,T,,true,true,TypeError,TypeError"},
	{"a class extends any constructor", `
		function P(x) { this.x = x; this.t = new.target } P.prototype.hi = function () { return 'hi' + this.x }; const err = f => { try { f(); return 'no error' } catch (e) { return e.name } };
		class A extends P {} class C extends Object { constructor(o) { super(o); this.own = 1 } } class N extends null { static s() { return 's' } }
		const o = { p: 1 }, c = new C(o), a = new A(3); const Q = P.bind(); Q.prototype = 3;
		[a.hi(), a.t === A, a instanceof P, new (class extends new Proxy(P, {}) {})(6).x, err(() => class extends Q {}), (Q.prototype = P.prototype, new (class extends Q {})(5).hi()),
			c === o, Object.getPrototypeOf(o) === Object.prototype, o.own, c instanceof C, N.s(), Object.getPrototypeOf(N.prototype), err(() => new N()),
			err(() => { class X extends (() => 1) {} })].join()`,
		"hi3,true,true,6,TypeError,hi5,false,true,,true,s,,TypeError,TypeError"},
	{"Iterator.concat, zip and zipKeyed", `
		const err = f => { try { return f() } catch (e) { return e.name } }; const log = [];
		const src = (n, vals) => ({ i: 0, next() { return this.i < vals.length ? { value: vals[this.i++], done: false } : { value: 0, done: true } }, return() { log.push(n); return {} } });
		const a = Iterator.concat([1, 2], new Set([3]), 'x' && { [Symbol.iterator]: () => src('c', [4, 5]) }); a.next(); a.next(); a.next(); a.next(); a.return();
		const rows = [...Iterator.zip([[1, 2], 'ab' && ['a', 'b', 'c']])].join('|'), long = [...Iterator.zip([[1], ['a', 'b']], { mode: 'longest', padding: ['?'] })].join('|');
		const short = Iterator.zip([src('p', [1, 2, 3]), src('q', [1]), src('r', [1, 2])]); short.next(); short.next();
		const keyed = Iterator.zipKeyed({ x: [1, 2], y: undefined, z: [3, 4] }).next().value;
		[[...Iterator.concat([1], [], [2])].join('/'), a.next().done, rows, long, log.join('/'), JSON.stringify(keyed), Object.getPrototypeOf(keyed),
			err(() => [...Iterator.zip([[1], [1, 2]], { mode: 'strict' })]), err(() => Iterator.zip([1])), err(() => Iterator.concat('ab')), err(() => Iterator.zip([], { mode: 'x' })),
			Object.prototype.toString.call(a), Object.prototype.toString.call([].values()), Object.prototype.toString.call(new Map().keys())].join()`,
		"1/2,true,1,a|2,b,1,a|?,b,c/r/p,{\"x\":1,\"z\":3},,TypeError,TypeError,TypeError,TypeError,[object Iterator Helper],[object Array Iterator],[object Map Iterator]"},
	{"iterator chunks, windows, includes and join", `
		const err = f => { try { return f() } catch (e) { return e.name } }; const it = (...a) => a.values(); let closed = 0;
		const src = { __proto__: Iterator.prototype, get next() { throw new Error('read') }, return() { closed++; return {} } };
		const w = it(1, 2, 3).windows(2), w1 = w.next().value; w1.push(9);
		[JSON.stringify([...it(1, 2, 3).chunks(2)]), JSON.stringify(w.next().value), [...it(1).windows(2)].length, JSON.stringify([...it(1).windows(2, 'allow-partial')]), JSON.stringify([...it(1, 2).windows(2, 'allow-partial')]),
			it(1, NaN).includes(NaN), it(1, 2).includes(1, 1), it(1, null, 'a').join('-'), it().join(),
			err(() => src.chunks(0)), err(() => src.windows('2')), err(() => src.includes(1, -1)), err(() => src.join(Symbol())), err(() => src.map(1)), err(() => src.take(NaN)), err(() => src.reduce()), closed].join()`,
		"[[1,2],[3]],[2,3],0,[[1]],[[1,2]],true,false,1--a,,RangeError,TypeError,RangeError,TypeError,TypeError,RangeError,TypeError,7"},
	{"a derived constructor's this before super", `
		const err = f => { try { return f() } catch (e) { return e.name } }; class B {}
		const make = [
			() => class extends B { #x = 1; constructor() { this.#x; super() } }, () => class extends B { #m() {} constructor() { this.#m(); super() } },
			() => class extends B { #x = 1; constructor() { this.#x = 1; super() } }, () => class extends B { #x = 1; constructor() { this.#x = (super(), 1) } },
			() => class extends B { #x = 1; constructor() { this.#x += (super(), 1) } }, () => class extends B { #x = 1; constructor() { this.#x ??= (super(), 1) } },
			() => class extends B { #x = 1; constructor() { #x in this; super() } }, () => class extends B { #x = 1; constructor() { (() => { this.#x = 1 })(); super() } },
			() => class extends B { #x = 1; constructor(a = this.#x) { super() } }, () => class extends B { #x = 1; constructor(a = (this.#x = (super(), 1))) {} },
			() => class extends B { constructor(a = this) { super() } }, () => class extends B { constructor(a = () => this, b = a()) { super() } },
		].map(f => err(() => { new (f())(); return 'none' }));
		class D extends B { #x = 1; constructor(a = (super(), 2), f = () => this.#x) { this.#x += a; this.y = f() } }
		class E extends B { #x; constructor() { [this.#x] = (super(), [7]); this.y = this.#x } }
		[make.every(e => e === 'ReferenceError'), make.length, new D().y, err(() => new D(4)), new E().y].join()`, "true,12,3,ReferenceError,7"},
	{"a literal's __proto__ is its prototype", `
		const base = { hi() { return 'hi' + this.n } }, __proto__ = 5;
		const a = { n: 1, __proto__: base }, b = { __proto__: null, x: 1 }, c = { __proto__: 3 }, d = { ['__proto__']: 4 }, e = { __proto__ }, f = { '__proto__': base, hi() { return super.hi() + '!' }, n: 2 };
		[a.hi(), Object.keys(a).join(), Object.getPrototypeOf(b), Object.getPrototypeOf(c) === Object.prototype, Object.keys(c).length, Object.keys(d).join(), e.__proto__, f.hi(), Object.keys(globalThis).includes('Array')].join()`,
		"hi1,n,,true,0,__proto__,5,hi2!,false"},
}

// TestStandard runs the cases above.
func TestStandard(t *testing.T) {
	for _, c := range standardCases {
		t.Run(strings.ReplaceAll(c.name, " ", "-"), func(t *testing.T) {
			s := extendedSession()
			val, err := s.EvalProgram(c.src)
			if err != nil {
				t.Fatal(err)
			}
			if got := s.VM().Text(val.Str()); got != c.want {
				t.Fatalf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

// TestTypedArrayGettersWithoutPrototype checks that the parent's getters tell
// a typed array by what it is: one cut from its prototype still answers, and a
// buffer or a DataView put under the prototype still does not. A program has
// no Object.setPrototypeOf, so the test sets the prototypes itself.
func TestTypedArrayGettersWithoutPrototype(t *testing.T) {
	// Move each object's prototype.
	s := extendedSession()
	object := func(src string) *vm.Obj {
		t.Helper()
		val, err := s.EvalProgram(src)
		if err != nil {
			t.Fatal(err)
		}
		return s.VM().Obj(val.Obj())
	}
	parent := s.VM().Obj(s.VM().Realm.BytesProtos[vm.BytesElemUint8]).Proto
	object(`globalThis.u = new Uint16Array(new ArrayBuffer(8), 2, 3); u`).Proto = vm.NoID
	object(`globalThis.ab = new ArrayBuffer(8); ab`).Proto = parent
	object(`globalThis.dv = new DataView(ab); dv`).Proto = parent

	// Read every getter of each.
	val, err := s.EvalProgram(`
		const P = Object.getPrototypeOf(Uint8Array.prototype);
		const read = (k, o) => { try { const v = Object.getOwnPropertyDescriptor(P, k).get.call(o); return typeof v === 'object' ? v.byteLength : v } catch (e) { return e.name } };
		[u, ab, dv].map(o => ['length', 'byteLength', 'byteOffset', 'buffer'].map(k => read(k, o)).join('/')).join()`)
	if err != nil {
		t.Fatal(err)
	}
	const bad = "TypeError/TypeError/TypeError/TypeError"
	if got, want := s.VM().Text(val.Str()), "3/6/2/8,"+bad+","+bad; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// TestTypedArrayParentSnapshot checks that typed arrays find the shared
// members through a snapshot, and that a session without DefineGlobalThis
// keeps every member on each kind.
func TestTypedArrayParentSnapshot(t *testing.T) {
	// Save a session holding a view and the parent, whose kinds have lost
	// a constructor property.
	s := extendedSession()
	if _, err := s.EvalProgram(`globalThis.u = new Uint16Array([1, 2, 3]); globalThis.T = Object.getPrototypeOf(Uint16Array); delete Uint8Array.prototype.constructor; 0`); err != nil {
		t.Fatal(err)
	}
	blob, err := s.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	// Call each sort of member in another session.
	r := extendedSession()
	if err := r.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	const src = `[u.length, u.byteLength, u.slice(1).join('/'), [...u].length, T.prototype.isPrototypeOf(u), u[Symbol.toStringTag], Uint8Array.of(9)[0], T.name].join()`
	val, err := r.EvalProgram(src)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := r.VM().Text(val.Str()), "3,6,2/3,3,true,Uint16Array,9,TypedArray"; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}

	// The default surface stays as psychoscript has it.
	plain := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard})
	val, err = plain.EvalProgram(`[Object.hasOwn(Uint8Array, 'from'), Object.hasOwn(Uint8Array.prototype, 'slice')].join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got := plain.VM().Text(val.Str()); got != "true,true" {
		t.Fatalf("got %s", got)
	}
}

// TestWrapperSnapshot checks that a wrapper object keeps its primitive through
// a snapshot, and that a session without DefineGlobalThis makes none.
func TestWrapperSnapshot(t *testing.T) {
	// Save wrappers of a string, which the snapshot names by text, and a number.
	s := extendedSession()
	if _, err := s.EvalProgram(`globalThis.w = new String('héllo'); w.extra = 1; globalThis.n = new Number(4); 0`); err != nil {
		t.Fatal(err)
	}
	blob, err := s.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	// Read them in another session.
	r := extendedSession()
	if err := r.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	val, err := r.EvalProgram(`[typeof w, w.length, w[1], w + '!', w.extra, n * 2, w instanceof String].join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := r.VM().Text(val.Str()), "object,5,é,héllo!,1,8,true"; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}

	// The default surface refuses them, as it does new.target.
	for _, src := range []string{"new String('a')", "new Number(1)", "new Boolean(true)", "(function () { return new.target })()", "class A extends null {}"} {
		plain := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard})
		if val, err := plain.EvalProgram(src); err == nil {
			t.Errorf("%s gave %s", src, plain.VM().DescribeValue(val))
		}
	}
}
