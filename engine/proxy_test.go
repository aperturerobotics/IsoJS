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
	{"for in asks what is above a proxy", `
		const err = f => { try { return f() } catch (e) { return e.name } }; const log = []; const above = { b: 1, a: 2 };
		const keys = o => { const out = []; for (const k in o) out.push(k); return out.join('/') };
		const p = new Proxy({ a: 1 }, { ownKeys(t) { log.push('keys'); return Reflect.ownKeys(t) }, getPrototypeOf() { log.push('proto'); return above } });
		const r = Proxy.revocable({ a: 1 }, { getOwnPropertyDescriptor(t, k) { r.revoke(); return Reflect.getOwnPropertyDescriptor(t, k) } });
		const q = Proxy.revocable({ a: 1 }, { getPrototypeOf() { q.revoke(); return q.proxy } });
		[keys(p), keys(Object.create(p, { c: { value: 1, enumerable: true } })), log.join('/'), keys(new Proxy({ a: 1 }, { getPrototypeOf: () => null })),
			keys(new Proxy(Object.create({ z: 1 }), {})), err(() => keys(r.proxy)), err(() => keys(q.proxy)), err(() => keys(new Proxy({}, { getPrototypeOf: () => 1 }))),
			err(() => keys(new Proxy({}, { getPrototypeOf() { throw new RangeError() } })))].join()`,
		"a/b,c/a/b,keys/proto/keys/proto,a,z,TypeError,TypeError,TypeError,RangeError"},
	{"JSON of a proxy that toJSON revokes", `
		const r = Proxy.revocable([1], { get(t, k) { if (k === 'toJSON') r.revoke(); return t[k] } });
		let e; try { JSON.stringify(r.proxy) } catch (x) { e = x } e.message`, "Cannot perform 'IsArray' on a proxy that has been revoked"},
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
	{"a write keeps the outermost receiver", `
		const log = []; const t = {}; const inner = new Proxy(t, { set(o, k, v, r) { log.push(r === outer); return Reflect.set(o, k, v, r) } });
		const outer = new Proxy(inner, {}); outer.x = 1;
		const s = { set y(v) { log.push(this === outer2) } }; const outer2 = new Proxy(new Proxy(s, {}), {}); outer2.y = 1;
		[log.join(), t.x].join()`,
		"true,true,1"},
	{"for in reads the trap once and goes on to the prototypes", `
		let reads = 0, calls = 0; const proto = { up: 1, own: 2 }; const t = Object.create(proto, { own: { value: 1, enumerable: false, configurable: true }, a: { value: 1, enumerable: true, configurable: true } });
		const p = new Proxy(t, { get ownKeys() { reads++; return o => { calls++; return Reflect.ownKeys(o) } } });
		const out = []; for (const k in p) out.push(k); [out.join('/'), reads, calls].join()`,
		"a/up,1,1"},
	{"a proxy on the prototype chain", `
		const log = []; const t = { base: 1, set acc(v) { log.push('acc' + v + (this === o)) } };
		const p = new Proxy(t, {
			has(o, k) { log.push('has ' + k); return k in o }, get(t, k, r) { log.push('get ' + String(k) + (r === o)); return t[k] },
			set(t, k, v, r) { log.push('set ' + k + (r === o)); return Reflect.set(t, k, v, r) }, ownKeys(t) { log.push('keys'); return Reflect.ownKeys(t) },
		});
		const o = Object.create(Object.create(p)); o.own = 1; o.own = 2; o.acc = 3;
		const res = ['own' in o, 'base' in o, 'none' in o, o.base, Object.keys(o).join('/'), 'own' in t]; const loop = []; for (const k in o) loop.push(k);
		[...res, loop.join('/'), ...log].join()`,
		"true,true,false,1,own,false,own/base/acc,set owntrue,set acctrue,acc3true,has base,has none,get basetrue,keys"},
	{"a proxy above an object refuses its write", `
		const o = Object.create(new Proxy({}, { set: () => false })); let threw = ''; try { o.x = 1 } catch (e) { threw = e.name }
		const plain = Object.create(new Proxy({}, {})); plain.x = 1; plain['y'] = 2;
		const seen = []; Object.assign(Object.create(new Proxy({}, { set(t, k) { seen.push(k); return true } })), { m: 1, n: 2 });
		[threw, 'x' in o, Reflect.set(o, 'x', 1), JSON.stringify(plain), seen.join('/')].join()`,
		`TypeError,false,false,{"x":1,"y":2},m/n`},
	{"JSON takes any length of a proxied array", `
		const len = n => JSON.stringify(new Proxy([1, 2], { get: (t, k) => k === 'length' ? n : t[k] }));
		[len(-1), len('2'), len(NaN), len(undefined), len(1.9), len({ valueOf: () => 1 })].join('|')`,
		"[]|[1,2]|[]|[]|[1]|[1]"},
	{"construct and apply traps", `
		class A { constructor(x) { this.x = x } }
		const P = new Proxy(A, { construct: (T, args) => new T(args[0] * 2) });
		const f = new Proxy(function () {}, { apply: (t, self, args) => self.k + args.join('') });
		const bad = new Proxy(A, { construct: () => 1 }); let threw = ''; try { new bad() } catch (e) { threw = e.name }
		[new P(4).x, Reflect.construct(P, [5]).x, f.call({ k: 'k' }, 1, 2), Reflect.apply(f, { k: 'j' }, [3]), threw].join()`,
		"8,10,k12,j3,TypeError"},
	{"a revoked proxy refuses everything", `
		const err = f => { try { f(); return 'no error' } catch (e) { return e.name } };
		const { proxy: p, revoke } = Proxy.revocable({ a: 1 }, {}), F = Proxy.revocable(class {}, {}), g = Proxy.revocable(() => 1, {}), arr = Proxy.revocable([1], {});
		const before = [p.a, new F.proxy() instanceof F.proxy, g.proxy()].join('/'), outer = new Proxy(p, {}); revoke(); revoke(); F.revoke(); g.revoke(); arr.revoke();
		const ops = [() => p.a, () => { p.a = 1 }, () => 'a' in p, () => delete p.a, () => Object.keys(p), () => Object.getPrototypeOf(p), () => Object.isExtensible(p),
			() => Object.freeze(p), () => Object.isFrozen(p), () => Object.defineProperty(p, 'x', {}), () => Reflect.set(p, 'a', 1), () => p instanceof Object, () => ({}).isPrototypeOf(p),
			() => Reflect.ownKeys(p), () => new F.proxy(), () => g.proxy(), () => Array.isArray(arr.proxy), () => JSON.stringify(p), () => ({ ...p }), () => outer.a, () => Object.freeze(outer)];
		[before, new Set(ops.map(err)).size, err(ops[0]), typeof p, typeof F.proxy, typeof g.proxy, revoke.name === '', revoke.length, Proxy.length].join()`,
		"1/true/1,1,TypeError,object,function,function,true,0,2"},
	{"traps for the whole object", `
		const log = [], t = { a: 1 }, proto = { mark: 1 }; const say = (n, r) => (...a) => { log.push(n + (a[0] === t)); return r(...a) };
		const p = new Proxy(t, { getPrototypeOf: say('proto', () => proto), isExtensible: say('ext', Reflect.isExtensible), preventExtensions: say('prevent', Reflect.preventExtensions),
			defineProperty: say('define', (t, k, d) => { log.push(k + Object.keys(d).join('/')); return Reflect.defineProperty(t, k, d) }) });
		const out = [Object.getPrototypeOf(p) === proto, proto.isPrototypeOf(p), Reflect.isExtensible(p)]; p.b = 2; p.a = 3; Object.defineProperty(p, 'c', { get: undefined }); Object.seal(p);
		out.concat(Object.isSealed(t), JSON.stringify(t), log).join()`,
		"true,true,true,true,{\"a\":3,\"b\":2},prototrue,prototrue,exttrue,definetrue,bvalue/writable/enumerable/configurable,definetrue,avalue,definetrue,cget,preventtrue,definetrue,aconfigurable,definetrue,bconfigurable,definetrue,cconfigurable"},
	{"a trap cannot misreport what its target fixed", `
		const t = Object.defineProperty({ free: 1 }, 'fixed', { value: 1 }), shut = Object.preventExtensions({ a: 1 }); const err = f => { try { return String(f()) } catch (e) { return e.name } };
		const all = o => new Proxy(o, { get: () => 2, set: () => true, has: () => false, deleteProperty: () => true, ownKeys: () => ['x'], getOwnPropertyDescriptor: () => undefined,
			defineProperty: () => true, isExtensible: () => !Object.isExtensible(o), preventExtensions: () => true, getPrototypeOf: () => null });
		const p = all(t), q = all(shut);
		[() => p.free, () => p.fixed, () => { p.fixed = 2 }, () => { p.fixed = 1 }, () => 'free' in p, () => 'fixed' in p, () => delete p.fixed, () => delete p.free, () => Object.keys(p),
			() => Object.getOwnPropertyDescriptor(p, 'free'), () => Object.getOwnPropertyDescriptor(p, 'fixed'), () => Object.isExtensible(p), () => Object.preventExtensions(p), () => Object.getPrototypeOf(p),
			() => 'a' in q, () => delete q.a, () => Reflect.ownKeys(q), () => Object.defineProperty(q, 'z', {}) === q, () => Object.getPrototypeOf(q),
			() => Reflect.ownKeys(new Proxy({}, { ownKeys: () => ['a', 'a'] })), () => Reflect.ownKeys(new Proxy({}, { ownKeys: () => ({ length: 1, 0: 'k' }) }))].map(err).join()`,
		"2,TypeError,TypeError,undefined,false,TypeError,TypeError,true,TypeError,undefined,TypeError,TypeError,TypeError,null,TypeError,TypeError,TypeError,TypeError,TypeError,TypeError,k"},
}

// reflectCases are Reflect programs in the same form.
var reflectCases = []struct{ name, src, want string }{
	{"the receiver reaches accessors", `
		const o = { get me() { return this.n }, set me(v) { this.n = v } }; const r = { n: 1 };
		const got = Reflect.get(o, 'me', r); const ok = Reflect.set(o, 'me', 5, r);
		[got, ok, r.n, o.n, Reflect.get(o, 'me')].join()`,
		"1,true,5,,"},
	{"a plain write lands on the receiver", `
		const t = { a: 1 }, r = { a: 5 }, ro = Object.freeze({}), acc = { get a() { return 9 } };
		const heir = Object.create({ set b(v) { throw new Error('consulted') } });
		const res = [Reflect.set(t, 'a', 2, r), Reflect.set(t, 'b', 3, r), Reflect.set(t, 'a', 7, 1), Reflect.set(t, 'a', 7, ro), Reflect.set(t, 'a', 7, acc),
			Reflect.set(Object.freeze({ z: 1 }), 'z', 2, r), Reflect.set({}, 'b', 4, heir)];
		[...res, JSON.stringify([t, r, heir])].join()`,
		`true,true,false,false,false,false,true,[{"a":1},{"a":2,"b":3},{"b":4}]`},
	{"a failed conversion or length throws", `
		const err = f => { try { return f() } catch (e) { return e.name + ' ' + (e.message === 'mine') } };
		const bad = { set x(v) { throw new TypeError('mine') } };
		[err(() => Reflect.set([], 'length', -1)), err(() => Reflect.set(new BigInt64Array(1), 0, 1)), err(() => Reflect.set(bad, 'x', 1)), err(() => Reflect.set(new Proxy(bad, {}), 'x', 1)),
			err(() => Reflect.defineProperty([], 'length', { value: -1 })), err(() => Reflect.set(Object.freeze([1]), 'length', 0))].join()`,
		"RangeError false,TypeError false,TypeError true,TypeError true,RangeError false,false"},
	{"a descriptor is read through a proxy", `
		const d = new Proxy({}, { has: (t, k) => k === 'value' || k === 'enumerable', get: (t, k) => k === 'value' ? 7 : true });
		const o = Object.defineProperty({}, 'x', d); JSON.stringify(Object.getOwnPropertyDescriptor(o, 'x'))`,
		`{"value":7,"writable":false,"enumerable":true,"configurable":false}`},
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

// TestRevokedProxySnapshot checks that a Proxy revoked, and one still to be
// revoked, stay so through a snapshot.
func TestRevokedProxySnapshot(t *testing.T) {
	s := extendedSession()
	if _, err := s.EvalProgram("globalThis.a = Proxy.revocable(() => 1, {}); globalThis.b = Proxy.revocable({ x: 1 }, {}); a.revoke(); 0"); err != nil {
		t.Fatal(err)
	}
	blob, err := s.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	r := extendedSession()
	if err := r.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	val, err := r.EvalProgram("const err = f => { try { return f() } catch (e) { return e.name } }; [typeof a.proxy, err(() => a.proxy()), err(() => a.revoke()), b.proxy.x, b.revoke(), err(() => b.proxy.x)].join()")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := r.VM().Text(val.Str()), "function,TypeError,,1,,TypeError"; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// TestEndlessPrototypeTrap checks that a run's time limit ends a prototype
// chain that a native trap keeps from ending.
func TestEndlessPrototypeTrap(t *testing.T) {
	timeout := uint64(50)
	s := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: true, Limits: vm.Limits{TimeoutMS: &timeout}})
	if _, err := s.EvalProgram("const h = {}; const p = new Proxy({}, h); h.getPrototypeOf = Object.bind(null, p); p instanceof Map"); err == nil {
		t.Fatal("the walk ended")
	}
}
