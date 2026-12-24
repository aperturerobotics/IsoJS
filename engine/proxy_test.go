package engine_test

import (
	"io"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// proxyCases are programs whose completion value is a string, each checked
// against what a standard JavaScript engine gives.
var proxyCases = []struct{ name, src, want string }{
	{"write reaches the target", `
		const t = { a: 1 }; const p = new Proxy(t, {});
		p.b = 2; p['c'] = 3; p.a++; delete p.b;
		JSON.stringify([t, p.a, 'c' in p, 'b' in p])`,
		`[{"a":2,"c":3},2,true,false]`},
	{"traps see the target, key, value and receiver", `
		const log = []; const t = { a: 1 };
		const p = new Proxy(t, {
			get(o, k, r) { log.push('get ' + String(k) + (o === t) + (r === p)); return o[k] },
			set(o, k, v, r) { log.push('set ' + k + v + (r === p)); o[k] = v * 2; return true },
			has(o, k) { log.push('has ' + k); return k === 'magic' },
			deleteProperty(o, k) { log.push('delete ' + k); return delete o[k] },
		});
		p.a; p.x = 4; const seen = ['magic' in p, 'a' in p]; delete p.a;
		log.join() + '|' + seen.join() + '|' + JSON.stringify(t)`,
		`get atruetrue,set x4true,has magic,has a,delete a|true,false|{"x":8}`},
	{"a false trap refuses under strict code and answers Reflect", `
		const p = new Proxy({ a: 1 }, { set() { return false }, deleteProperty() { return false } });
		const err = f => { try { f(); return 'no error' } catch (e) { return e.name + ': ' + e.message } };
		[err(() => { p.a = 2 }), err(() => { delete p.a }), Reflect.set(p, 'a', 2), Reflect.deleteProperty(p, 'a'), p.a].join('|')`,
		"TypeError: 'set' on proxy: trap returned falsish for property 'a'|TypeError: 'deleteProperty' on proxy: trap returned falsish for property 'a'|false|false|1"},
	{"what a trap throws surfaces", `
		const boom = n => () => { throw new Error(n) };
		const p = new Proxy({}, { get: boom('get'), set: boom('set'), has: boom('has'), deleteProperty: boom('delete'), ownKeys: boom('keys'), getOwnPropertyDescriptor: boom('describe') });
		const err = f => { try { f(); return 'no error' } catch (e) { return e.message } };
		[() => p.a, () => { p.a = 1 }, () => 'a' in p, () => delete p.a, () => Object.keys(p), () => ({ ...p }),
		 () => { for (const k in p); }, () => Reflect.ownKeys(p), () => Reflect.set(p, 'a', 1), () => Object.hasOwn(p, 'a'),
		 () => Object.assign({}, p), () => Object.entries(p), () => Reflect.has(p, 'a')].map(err).join()`,
		"get,set,has,delete,keys,keys,keys,keys,set,describe,keys,keys,has"},
	{"own keys come from the target or the trap", `
		const plain = new Proxy({ a: 1, b: 2 }, {});
		const virtual = new Proxy({}, {
			ownKeys: () => ['x', 'y', 'hidden'],
			getOwnPropertyDescriptor: (t, k) => ({ value: 0, enumerable: k !== 'hidden', configurable: true }),
			get: (t, k) => typeof k === 'string' ? k + '!' : undefined,
		});
		const loop = o => { const out = []; for (const k in o) out.push(k); return out };
		JSON.stringify([Object.keys(plain), loop(plain), { ...plain }, Object.keys(virtual), loop(virtual), { ...virtual },
			Object.entries(virtual), Object.assign({}, virtual), Reflect.ownKeys(virtual), Object.getOwnPropertyNames(virtual), Object.hasOwn(virtual, 'any')])`,
		`[["a","b"],["a","b"],{"a":1,"b":2},["x","y"],["x","y"],{"x":"x!","y":"y!"},[["x","x!"],["y","y!"]],{"x":"x!","y":"y!"},["x","y","hidden"],["x","y","hidden"],true]`},
	{"accessors run on the proxy", `
		const t = { _n: 1, get self() { return this }, set n(v) { this._n = v; seen = this } }; let seen;
		const p = new Proxy(t, {}); p.n = 5;
		[p.self === p, seen === p, t._n].join()`,
		"true,true,5"},
	{"a proxy is of its target's type", `
		class A {} const f = new Proxy(() => 7, {}), arr = new Proxy([1, 2], {}), a = new Proxy(new A(), {});
		[typeof f, typeof arr, f(), Array.isArray(arr), a instanceof A, Object.getPrototypeOf(a) === A.prototype,
		 [3, 1].map(new Proxy(x => x * 2, {})).join('-'), arr.length, JSON.stringify({ arr, f })].join()`,
		`function,object,7,true,true,true,6-2,2,{"arr":[1,2]}`},
	{"JSON reads through the traps", `
		const p = new Proxy({ a: 1, b: { c: 2 } }, { get: (t, k) => typeof t[k] === 'number' ? t[k] + 10 : t[k] });
		const dated = new Proxy({}, { get: (t, k) => k === 'toJSON' ? () => 'form' : undefined });
		JSON.stringify({ p, dated, list: [p] })`,
		`{"p":{"a":11,"b":{"c":2}},"dated":"form","list":[{"a":11,"b":{"c":2}}]}`},
	{"freezing and defining reach the target", `
		const t = { a: 1 }; const p = new Proxy(t, {});
		Object.defineProperty(p, 'h', { value: 9 }); Object.freeze(p);
		let threw = ''; try { p.a = 2 } catch (e) { threw = e.name }
		[t.h, Object.isFrozen(t), Object.isFrozen(p), Object.isExtensible(p), threw, t.a].join()`,
		"9,true,true,false,TypeError,1"},
	{"proxies nest", `
		const inner = new Proxy({ a: 1 }, { get: (t, k, r) => k === 'a' ? t[k] + 1 : Reflect.get(t, k, r) });
		const outer = new Proxy(inner, {}); outer.b = 3;
		JSON.stringify([outer, Object.keys(outer), 'b' in inner])`,
		`[{"a":2,"b":3},["a","b"],true]`},
	{"a proxy may be stored on its own target", `
		const t = {}; const p = new Proxy(t, { set(o, k, v) { o[k] = typeof v; return true } });
		p.me = p; p['me2'] = p; JSON.stringify(t)`,
		`{"me":"object","me2":"object"}`},
	{"construct and apply traps", `
		class A { constructor(x) { this.x = x } }
		const P = new Proxy(A, { construct: (T, args) => new T(args[0] * 2) });
		const f = new Proxy(function () {}, { apply: (t, self, args) => self.k + args.join('') });
		const bad = new Proxy(A, { construct: () => 1 }); let threw = ''; try { new bad() } catch (e) { threw = e.name }
		[new P(4).x, Reflect.construct(P, [5]).x, f.call({ k: 'k' }, 1, 2), Reflect.apply(f, { k: 'j' }, [3]), threw].join()`,
		"8,10,k12,j3,TypeError"},
}

// reflectCases are Reflect programs in the same form.
var reflectCases = []struct{ name, src, want string }{
	{"the receiver reaches accessors", `
		const o = { get me() { return this.n }, set me(v) { this.n = v } }; const r = { n: 1 };
		const got = Reflect.get(o, 'me', r); const ok = Reflect.set(o, 'me', 5, r);
		[got, ok, r.n, o.n, Reflect.get(o, 'me')].join()`,
		"1,true,5,,"},
	{"refusals answer false and throws surface", `
		const f = Object.freeze({ a: 1 }); const bad = { set x(v) { throw new Error('mine') } };
		let threw = ''; try { Reflect.set(bad, 'x', 1) } catch (e) { threw = e.message }
		[Reflect.set(f, 'a', 2), Reflect.deleteProperty(f, 'a'), Reflect.defineProperty(f, 'b', { value: 1 }), Reflect.set({ get y() { return 1 } }, 'y', 2), threw].join()`,
		"false,false,false,false,mine"},
	{"descriptors, extensibility and prototypes", `
		class A {} const o = new A();
		const made = Reflect.defineProperty(o, 'k', { value: 3, enumerable: true });
		const before = Reflect.isExtensible(o); Reflect.preventExtensions(o);
		JSON.stringify([made, Reflect.getOwnPropertyDescriptor(o, 'k'), Reflect.getOwnPropertyDescriptor(o, 'z') === undefined, before,
			Reflect.isExtensible(o), Reflect.getPrototypeOf(o) === A.prototype, Reflect.getPrototypeOf(Object.create(null))])`,
		`[true,{"value":3,"writable":false,"enumerable":true,"configurable":false},true,true,false,true,null]`},
	{"argument lists", `
		const n = (...a) => a.length + ':' + a.map(x => typeof x).join('/');
		const err = f => { try { f(); return 'no error' } catch (e) { return e.name } };
		[Reflect.apply(n, null, [1, , 'x']), Reflect.apply(n, null, { length: 2, 0: 'a' }), err(() => Reflect.apply(n, null)), err(() => Reflect.apply({}, null, [])),
		 err(() => Reflect.construct(n, [])), err(() => Reflect.get(1, 'a'))].join('|')`,
		"3:number/undefined/string|2:string/undefined|TypeError|TypeError|TypeError|TypeError"},
	{"slice copies typed arrays", `
		const u = new Uint8Array([1, 2, 3, 4]); const s = (...a) => Array.prototype.slice.call(u, ...a);
		[Array.isArray(s()), s().join(''), s(-2).join(''), s(1, -1).join(''), s(3, 1).length, s(-Infinity, Infinity).join(''), [5, 6].slice(1).join('')].join()`,
		"true,1234,34,23,0,1234,6"},
	{"dynamic functions", `
		const add = new Function('a', 'b', 'return a + b'); const Async = (async () => {}).constructor;
		const p = new Async('x', 'return await x')(4);
		let threw = ''; try { new Function('return (') } catch (e) { threw = e.name }
		[add(2, 3), typeof new Function()(), typeof p.then, threw, add instanceof Function].join()`,
		"5,undefined,function,SyntaxError,true"},
}

// extendedSession is a session with every ES6 extension on.
func extendedSession() *engine.Session {
	return engine.NewSessionWithConfig(engine.SessionConfig{
		Stdout: io.Discard, DefineGlobalThis: true, AllowDynamicFunction: true,
		Limits: vm.Limits{AllowFunctionConstructors: true},
	})
}

// TestProxyReflect runs the Proxy and Reflect cases.
func TestProxyReflect(t *testing.T) {
	for _, c := range append(proxyCases, reflectCases...) {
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

// TestProxySnapshot checks that a Proxy keeps its target and handler through a
// snapshot.
func TestProxySnapshot(t *testing.T) {
	// Save a session holding a Proxy in a global.
	s := extendedSession()
	if _, err := s.EvalProgram(`globalThis.t = { a: 1 }; globalThis.p = new Proxy(t, { get: (o, k) => o[k] + 1 }); 0`); err != nil {
		t.Fatal(err)
	}
	blob, err := s.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	// Read and write through it in another session.
	r := extendedSession()
	if err := r.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	val, err := r.EvalProgram(`p.b = 5; [p.a, p.b, t.b, 'b' in p].join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := r.VM().Text(val.Str()), "2,6,5,true"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
