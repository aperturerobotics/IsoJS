const L = (...a) => console.log(...a.map((x) => (typeof x === "string" ? x : JSON.stringify(x))));
const S = (p) => p.then((v) => ["ok", v], (e) => ["rej", e && e.constructor && e.constructor.name, e && e.message]);
function* gen() { yield 1; yield 2; }
const jobs = {
  agArr: () => (async function* () { yield* [1, 2]; })().next(),
  doneGen: async () => { const g = gen(); [...g]; const out = []; for await (const x of g) out.push(x); return out; },
  runGen: async () => { let it, p; function* s() { p = (async () => { for await (const x of it); })(); yield 1; } it = s(); it.next(); return S(p); },
  closeNoThrowObj: async () => { const sync = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; }, return() { L("ret"); return {}; } }; async function* ag() { yield* sync; } const g = ag(); await g.next(); return S(g.throw(new Error("x"))); },
  closeNoThrowPrim: async () => { const sync = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; }, return() { return 5; } }; async function* ag() { yield* sync; } const g = ag(); await g.next(); return S(g.throw(new Error("x"))); },
  closeNoThrowRetThrows: async () => { const sync = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; }, return() { throw new RangeError("r"); } }; async function* ag() { yield* sync; } const g = ag(); await g.next(); return S(g.throw(new Error("x"))); },
  closeNoThrowNoRet: async () => { const sync = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; } }; async function* ag() { yield* sync; } const g = ag(); await g.next(); return S(g.throw(new Error("x"))); },
  throwPresent: async () => { const sync = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; }, throw(e) { return { done: true, value: "t" + e.message }; } }; async function* ag() { return yield* sync; } const g = ag(); await g.next(); return S(g.throw(new Error("x"))); },
  retGetters: async () => { const sync = { [Symbol.iterator]() { return this; }, next() { return { get done() { return false; }, get value() { return 7; } }; }, return(v) { return { get done() { return true; }, get value() { return "r" + v; } }; } }; async function* ag() { yield* sync; } const g = ag(); const a = await g.next(); return [a, await g.return("z")]; },
  retGetterThrows: async () => { const sync = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; }, return() { return { get done() { throw new EvalError("gd"); } }; } }; async function* ag() { yield* sync; } const g = ag(); await g.next(); return S(g.return(1)); },
  asyncGetter: async () => { const o = {}; Object.defineProperty(o, Symbol.asyncIterator, { get() { L("get ai"); return undefined; } }); o[Symbol.iterator] = function* () { yield 8; }; const out = []; for await (const x of o) out.push(x); return out; },
  asyncGetterNull: async () => { const o = {}; Object.defineProperty(o, Symbol.asyncIterator, { get() { return null; } }); const out = []; for await (const x of o) out.push(x); return out; },
  asyncGetterNon: async () => { const o = {}; Object.defineProperty(o, Symbol.asyncIterator, { get() { return 5; } }); for await (const x of o); },
  asyncGetterThrow: async () => { const o = {}; Object.defineProperty(o, Symbol.asyncIterator, { get() { throw new URIError("ga"); } }); for await (const x of o); },
  asyncNextNon: async () => { const o = { [Symbol.asyncIterator]() { return { next: 5 }; } }; for await (const x of o); },
  asyncNextGetter: async () => { const o = {}; Object.defineProperty(o, Symbol.asyncIterator, { get() { return () => ({ get next() { L("get next"); return 3; } }); } }); for await (const x of o); },
  asyncNextGetterOk: async () => { let i = 0; const o = {}; Object.defineProperty(o, Symbol.asyncIterator, { get() { return () => ({ get next() { L("gn"); return () => Promise.resolve({ done: ++i > 2, value: i }); } }); } }); const out = []; for await (const x of o) out.push(x); return out; },
  asyncGenSrc: async () => { const o = {}; Object.defineProperty(o, Symbol.asyncIterator, { get() { return async function* () { yield 1; }; } }); const out = []; for await (const x of o) out.push(x); return out; },
  asyncSyncSrc: async () => { const o = {}; Object.defineProperty(o, Symbol.asyncIterator, { get() { return function () { return [4, 5][Symbol.iterator](); }; } }); const out = []; for await (const x of o) out.push(x); return out; },
  asyncFromSyncGen: async () => { const o = {}; Object.defineProperty(o, Symbol.asyncIterator, { get() { return function () { return gen(); }; } }); const out = []; for await (const x of o) out.push(x); return out; },
};
Promise.all(Object.entries(jobs).map(([k, f]) => S(Promise.resolve().then(f)).then((r) => L(k, r))));
