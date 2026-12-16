const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const j = (x) => JSON.stringify(x)
// Object called on each kind of value.
console.log(j(Object()), j(Object(null)), j(Object(undefined)), t(() => Object(1)), t(() => Object('a')), t(() => Object(true)), t(() => Object(1n)), t(() => typeof Object(Symbol.iterator)))
// keys, values and entries of strings, numbers and objects with getters.
const acc = { a: 1, get b() { return 2 }, c: 3 }
Object.defineProperty(acc, 'h', { get() { return 9 }, enumerable: false })
console.log(j(Object.keys('ab')), j(Object.values('ab')), j(Object.entries('a😀')), j(Object.keys(5)), j(Object.values(5)), j(Object.entries(true)), j(Object.keys(acc)), j(Object.values(acc)), j(Object.entries(acc)))
console.log(t(() => Object.keys(null)), t(() => Object.values(undefined)), t(() => Object.entries(null)))
// assign onto a promise and from sources with symbols and nullish entries.
const sym = Symbol.asyncIterator
const pr = Promise.resolve(1)
Object.assign(pr, { tag: 'x' })
console.log(pr.tag, j(Object.assign({}, null, undefined, { a: 1 }, 'xy')), Object.assign({}, { [sym]: 2 })[sym])
// fromEntries with getter entries and keys converting through toString.
const ent = { get 0() { return { toString() { return 'K' } } }, get 1() { return 'V' } }
const ent2 = { 0: 'p', get 1() { return 'q' } }
console.log(j(Object.fromEntries([ent, ent2, [{ toString() { return 'T' } }, 1], [1, 2]])), t(() => Object.fromEntries([1])), t(() => Object.fromEntries(null)))
// hasOwn on primitives.
console.log(Object.hasOwn('ab', 'length'), Object.hasOwn('ab', 1), Object.hasOwn('ab', 2), Object.hasOwn(5, 'x'), t(() => Object.hasOwn(null, 'x')))
// Integrity on primitives.
console.log(Object.freeze(1), Object.seal('s'), Object.preventExtensions(true), Object.isExtensible(1), Object.isFrozen(1), Object.isSealed('a'), Object.isExtensible(Object.preventExtensions({})))
// defineProperties with nullish, string and getter descriptors.
const tgt = {}
const descs = { get a() { return { value: 1, enumerable: true } } }
Object.defineProperty(descs, 'skip', { value: { value: 2 }, enumerable: false })
console.log(t(() => Object.defineProperties({}, null)), t(() => Object.defineProperties({}, undefined)), t(() => j(Object.defineProperties({}, 'ab'))), j(Object.defineProperties(tgt, descs)), j(Object.defineProperties({}, 5)), t(() => Object.defineProperties(1, {})), t(() => Object.defineProperty(1, 'a', {})))
console.log(j(Object.defineProperty({}, 'a', { value: 1, enumerable: true })), t(() => Object.defineProperty({}, 'a', { get() {}, value: 1 })))
// Descriptor readers on primitives.
console.log(t(() => Object.getOwnPropertyDescriptor(null, 'a')), t(() => Object.getOwnPropertyDescriptor(undefined, 'a')), j(Object.getOwnPropertyDescriptor('ab', 0)), j(Object.getOwnPropertyDescriptor('ab', 'length')), j(Object.getOwnPropertyDescriptor('ab', 5)), j(Object.getOwnPropertyDescriptor(5, 'a')))
console.log(j(Object.getOwnPropertyDescriptors('ab')), j(Object.getOwnPropertyDescriptors(5)), j(Object.getOwnPropertyNames('ab')), j(Object.getOwnPropertyNames(5)), Object.getOwnPropertySymbols(5).length, Object.getOwnPropertySymbols('a').length, t(() => Object.getOwnPropertyNames(null)))
console.log(Object.getPrototypeOf('a') === String.prototype, Object.getPrototypeOf(1n) === BigInt.prototype, Object.getPrototypeOf(1) === Number.prototype, Object.getPrototypeOf(true) === Boolean.prototype, Object.getPrototypeOf(sym) === Symbol.prototype, t(() => Object.getPrototypeOf(null)))
// Object.prototype methods on primitives.
const op = Object.prototype
console.log(op.hasOwnProperty.call('ab', '0'), op.hasOwnProperty.call('ab', 'length'), op.hasOwnProperty.call('ab', '3'), op.hasOwnProperty.call(1, 'a'), op.propertyIsEnumerable.call('ab', '0'), op.propertyIsEnumerable.call('ab', 'length'), t(() => op.isPrototypeOf.call(sym, {})), t(() => op.isPrototypeOf.call(1, 2)), op.isPrototypeOf.call({}, 2), op.isPrototypeOf.call(Array.prototype, []))
console.log(t(() => op.toLocaleString.call(null)), op.toLocaleString.call(1), ({ toString() { return 'own' } }).toLocaleString(), t(() => op.toLocaleString.call({ toString: 1 })))
// Object.prototype.toString tags.
const tag = (x) => op.toString.call(x)
async function af() {}
async function* agf() {}
function* gf() {}
function args() { return arguments }
console.log(tag(1), tag('s'), tag(true), tag(sym), tag(1n), tag(null), tag(undefined), tag(new Error('e')), tag(new TypeError('e')), tag([].keys()), tag(new Map().keys()), tag(new Set().values()), tag(new Map().entries()), tag('a'[Symbol.iterator]()))
console.log(tag(new Uint8Array(1).values()), tag(new URLSearchParams('a=1').keys()), tag(new Headers().keys()), tag(/a/), tag(new Date(0)), tag(new WeakMap()), tag(new WeakSet()), tag(new URL('http://a/')), tag(new URLSearchParams()), tag(new Headers()), tag(args()), tag(gf()), tag(gf), tag(af), tag(agf), tag(Math), tag(JSON), tag(new TextEncoder()), tag(new TextDecoder()), tag(Object.create(Math)), tag(Promise.resolve()), tag(new Map()), tag(new Set()), tag([1].values().map((x) => x)), tag(Iterator.from({ next() { return { done: true } } })), tag(new Float64Array(1)), tag(() => 1), tag(af.bind(null)), tag({ [Symbol.toStringTag]: 'Mine' }), tag({ [Symbol.toStringTag]: 5 }), tag(crypto))
// Function.prototype.toString, bind and apply edges.
console.log(t(() => Function.prototype.toString.call({})), t(() => Function.prototype.bind.call({})))
const f1 = function (a, b, c) {}
Object.defineProperty(f1, 'length', { value: Infinity })
Object.defineProperty(f1, 'name', { value: 5 })
const f2 = function (a) {}
Object.defineProperty(f2, 'length', { get() { return 'x' } })
Object.defineProperty(f2, 'name', { get() { return 'gn' } })
const b1 = f1.bind(null, 1), b2 = f2.bind(null), b3 = f1.bind(null, 1, 2, 3, 4)
console.log(b1.length, j(b1.name), b2.length, b2.name, b3.length)
function cnt() { return [...arguments].join('|') }
console.log(cnt.apply(null, { length: 3, 0: 'a', 2: 'c' }), t(() => cnt.apply(null, 5)), cnt.apply(null, null), cnt.apply(null, [1, , 3]), cnt.apply(null, { length: -1 }), t(() => cnt.apply(null, 'ab')), t(() => cnt.apply(null, Symbol.iterator)))
// Errors with a cause getter and a subclass whose prototype is read.
const withCause = { get cause() { return 'c' } }
console.log(new Error('m', withCause).cause, 'cause' in new Error('m', {}), new Error('m', { cause: undefined }).hasOwnProperty('cause'), new Error(undefined).hasOwnProperty('message'), new Error({ toString() { return 'obj' } }).message, new RangeError('r', 1).cause)
class E2 extends TypeError { constructor(m) { super(m) } }
console.log(new E2('x') instanceof E2, new E2('x').name, tag(new E2('x')))
// Symbol.prototype[Symbol.toPrimitive] and parseInt signs and radix prefixes.
console.log(Symbol.prototype[Symbol.toPrimitive].call(sym) === sym, t(() => Symbol.prototype[Symbol.toPrimitive].call(1)), parseInt('-0x1f'), parseInt('+0x1f'), parseInt('0x1f', 16), parseInt('0x1f', 10), parseInt('-'), parseInt('0x'), parseInt('-12'), parseInt(' +7 '), parseInt('z', 36), parseInt('1', 37), parseInt('11', 1), parseInt('11', 0))
// Typed array iterators are live iterators over the view.
const fa = new Float64Array([1.5, 2.5]), fit = fa.values()
console.log(j([...fa.entries()]), j([...new BigInt64Array([1n, 2n]).keys()]), [...new BigInt64Array([3n]).values()][0] === 3n, j(Object.keys(fit)), fit.next === [].values().next, tag(fa.keys()), tag(new Int16Array(1).entries()), j(fit.next()), (fa[1] = 9, j(fit.next())), j(fit.next()), j([...fit]), j(Array.from(new Int8Array([-1, 2]).values())), j(fa[Symbol.iterator] === fa.values))
