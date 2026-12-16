try { const t = Object.prototype.toString; console.log([Symbol(), new Error("x"), new TypeError("y"), [][Symbol.iterator](), new Map().keys(), "a"[Symbol.iterator](), (function* () {})(), Promise.resolve(), new Date(0), /x/, () => 1, null, undefined, 1n, JSON, Math, new Proxy({}, {}), Object.create(null), { [Symbol.toStringTag]: "Q" }, new Uint8Array(1), new ArrayBuffer(1), new DataView(new ArrayBuffer(1)), new WeakMap(), new Set().values(), Iterator.from([1]).map(x => x), arguments].map(v => t.call(v)).join()) } catch (e) { console.log(e.name, e.message) }
try { console.log(Object.defineProperties({}, { a: { value: 1, enumerable: true }, b: { get() { return 2 }, enumerable: true }, [Symbol.iterator]: { value: 3 } })) } catch (e) { console.log(e.name, e.message) }
try { Object.defineProperties({}, { get a() { throw new Error("dp") } }) } catch (e) { console.log(e.name, e.message) }
try { Object.defineProperties({}, { a: 5 }) } catch (e) { console.log(e.name, e.message) }
try { Object.defineProperties(1, {}) } catch (e) { console.log(e.name, e.message) }
try { console.log(Object.defineProperties({}, Object.create({ inh: { value: 1 } }, { own: { value: { value: 2, enumerable: true }, enumerable: true } }))) } catch (e) { console.log(e.name, e.message) }
try { console.log(Object.defineProperty({}, "a", { value: 1 }) !== null, Object.defineProperty([], "length", { value: 2 }).length) } catch (e) { console.log(e.name, e.message) }
try { Object.defineProperty({}, "a", { get: 5 }) } catch (e) { console.log(e.name, e.message) }
try { Object.defineProperty({}, "a", { get() {}, value: 1 }) } catch (e) { console.log(e.name, e.message) }
try { Object.defineProperty(Object.freeze({}), "a", { value: 1 }) } catch (e) { console.log(e.name, e.message) }
try { console.log(Object.getPrototypeOf(1) === Number.prototype, Object.getPrototypeOf("s") === String.prototype, Object.getPrototypeOf(Symbol()) === Symbol.prototype, Object.getPrototypeOf(1n) === BigInt.prototype) } catch (e) { console.log(e.name, e.message) }
try { Object.getPrototypeOf(null) } catch (e) { console.log(e.name, e.message) }
try { console.log(Object.prototype.isPrototypeOf.call(Number.prototype, 1), Object.prototype.isPrototypeOf.call(Object.prototype, Object.create(null)), Array.prototype.isPrototypeOf([])) } catch (e) { console.log(e.name, e.message) }
try { console.log(Function.prototype.toString.call(class A { m() {} }), Function.prototype.toString.call(Math.max), Function.prototype.toString.call((() => 1).bind()), Function.prototype.toString.call(async function* q() {})) } catch (e) { console.log(e.name, e.message) }
try { Function.prototype.toString.call({}) } catch (e) { console.log(e.name, e.message) }
try { console.log(Object.entries("ab"), Object.entries([1, , 3]), Object.values({ get a() { return 1 }, b: 2 }), Object.entries({ [Symbol()]: 1, x: 2 }), Object.entries(5)) } catch (e) { console.log(e.name, e.message) }
try { Object.entries(null) } catch (e) { console.log(e.name, e.message) }
try { console.log(Object(1) instanceof Number, Object(null), Object(undefined), typeof Object(Symbol()), Object("s").length, new Object(1n) instanceof BigInt) } catch (e) { console.log(e.name, e.message) }
try { console.log(Object.fromEntries([["a", 1], ["b", 2]].values()), Object.fromEntries(new Map([[Symbol.iterator, 1]]))) } catch (e) { console.log(e.name, e.message) }
try { Object.fromEntries([1]) } catch (e) { console.log(e.name, e.message) }
try { Object.fromEntries([["a", 1]].values().map(() => { throw new Error("fe") })) } catch (e) { console.log(e.name, e.message) }
try { console.log(Object.groupBy([1, 2, 3], x => x % 2 ? "odd" : "even"), Map.groupBy([1, 2, 3], x => x % 2).get(1)) } catch (e) { console.log(e.name, e.message) }
try { Object.groupBy([1], () => { throw new Error("gb") }) } catch (e) { console.log(e.name, e.message) }
try { console.log(Error.prototype.toString.call({ name: "", message: "m" }), Error.prototype.toString.call({ name: "N", message: "" }), Error.prototype.toString.call({}), String(new AggregateError([1], "agg")), new Error("c", { cause: 5 }).cause) } catch (e) { console.log(e.name, e.message) }
try { Error.prototype.toString.call(1) } catch (e) { console.log(e.name, e.message) }
try { console.log(Reflect.ownKeys(new Error("x")), Object.keys(Object.create(Error.prototype)), new (class extends TypeError {})("z").name) } catch (e) { console.log(e.name, e.message) }
