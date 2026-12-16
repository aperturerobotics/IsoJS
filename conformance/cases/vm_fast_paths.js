const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const s = (x) => (typeof x === 'bigint' ? x + 'n' : typeof x === 'object' && x !== null ? 'obj' : String(x))
const log = []
const ob = (n) => ({ valueOf() { log.push('v' + n); return n } })
// Fused arithmetic on locals with BigInts, strings and objects that convert.
function fused(a, b, c, d) {
  return [() => a * b + c, () => a + b * c, () => a - b * c, () => a * b - c, () => a * b + c * d, () => a / 2, () => a * 3, () => a - 1, () => a + b, () => a - b, () => b * a, () => a % b, () => a ** 2, () => -a, () => ~a].map((f) => s(t(f)))
}
console.log(fused(2n, 3n, 4n, 5n).join(' '))
console.log(fused('6', '2', '1', '3').join(' '))
console.log(fused(ob(2), ob(3), ob(4), ob(5)).join(' '), log.splice(0).join(''))
console.log(fused(2n, 3, 4, 5).join(' '), fused(Symbol.iterator, 1, 2, 3).join(' '))
function fused2(a, b, c) { const x = a * b + c; const y = a + b * c; const z = a - b * c; const w = a * b - c; return [x, y, z, w].map(s).join(',') }
console.log(fused2(1n, 2n, 3n), fused2('a', 2, 3), fused2(null, undefined, true), t(() => fused2(1n, 2n, 3)))
// Increments, decrements and compound assignment on locals holding other kinds.
function incs(v) { let a = v, b = v, c = v, d = v; a++; b--; ++c; --d; let e = v; e += 5; let f = v; f -= 5; return [a, b, c, d, e, f].map(s).join(',') }
console.log(t(() => incs(5n)), incs("7"), incs(null), incs(undefined), incs(ob(1)), t(() => incs(Symbol.iterator)), t(() => incs({ valueOf() { return {} }, toString() { return {} } })), log.splice(0).join(''))
function pre(o) { return [o.x++, o.x--, ++o.x, --o.x, o['y']++, ++o['y']].map(s).join(',') }
console.log(t(() => pre({ x: 1n, y: '3' })), pre({ x: 'q', y: null }), t(() => pre({ x: Symbol.iterator })))
// Loops whose bounds or counters are not plain numbers.
function loops(n) { const out = []; for (let i = 0; i < n; i++) out.push(s(i)); for (let i = 0; i <= n; i++) out.push(s(i)); for (let i = n; i > 0; i--) out.push(s(i)); return out.join('') }
console.log(loops(3), loops('2'), loops(2n), loops(ob(2)), loops(null), loops(NaN), loops('x'), log.splice(0).join(''))
function lp(a, b) { let n = 0; while (a < b) { a = a + 1; n++ } let m = 0; while (b <= a) { b = b + 1; m++; if (m > 3) break } return n + ':' + m + ':' + s(a) + ':' + s(b) }
console.log(lp('1', 3), t(() => lp(1n, 3n)), lp('a', 2), lp('b', 'a'), t(() => lp(1, 3n)), lp(ob(0), 2), lp(1, 'z'), lp(1.5, 4), log.splice(0).join(''))
function cmpI(x) { const r = []; if (x < 5) r.push('lt'); if (x <= 5) r.push('le'); if (x > 5) r.push('gt'); if (x >= 5) r.push('ge'); if (x == 5) r.push('eq'); if (x !== 5) r.push('ne'); return r.join('') }
console.log(['5', 5n, 4n, '6', null, undefined, ob(5), 'x', true].map(cmpI).join(' '), log.splice(0).join(''))
// Element access on locals: holes, getters, setters, strings, typed arrays and objects as indexes.
function elems(arr, i) { const a = arr[i]; const b = arr[i + 1]; arr[i] = 'w'; arr[i + 1] = 'w2'; return [a, b, arr[i], arr[i + 1]].map(s).join(',') }
const ga = { 0: 1, 2: 3, length: 3 }
console.log(t(() => Object.defineProperty([1], 0, { get() { return 1 } })))
Object.defineProperty(ga, 1, { get() { log.push('get1'); return 'g1' }, set(v) { log.push('set1=' + v) }, configurable: true })
console.log(t(() => elems([1, , 3], 0)), t(() => elems(ga, 0)), t(() => elems('abc', 1)), t(() => elems(new Int8Array(3), 1)), t(() => elems({ 1: 'o' }, '1')), t(() => elems([1, 2], 1.5)), t(() => elems([1, 2], -1)), t(() => elems([1, 2], 5)), log.splice(0).join(' '))
console.log(t(() => elems(null, 0)), t(() => elems(undefined, 0)), t(() => elems([1, 2], { toString() { return '0' } })), t(() => elems(new Map(), 0)), t(() => elems(Object.freeze([1, 2]), 0)))
function sum(arr) { let s = 0; for (let i = 0; i < arr.length; i++) s += arr[i]; for (let i = 0; i < arr.length; i++) arr[i] = arr[i] * 2; return s + '|' + JSON.stringify(arr) }
console.log(t(() => sum([1, 2, 3])), t(() => sum([1, '2', 3])), t(() => sum([1, , 3])), t(() => sum('123'.split(''))), t(() => sum([1n, 2n])), t(() => sum([1.5, 2.5])), t(() => sum(ga)), log.splice(0).join(' '))
function upd(arr, i) { arr[i] += 1; arr[i + 1] -= 1; arr[i] *= 2; return JSON.stringify(arr) }
console.log(t(() => upd([1, 2], 0)), t(() => upd(['a', 'b'], 0)), t(() => upd([1n, 2n].map(Number), 0)), t(() => upd([], 0)), t(() => upd([1n, 2n], 0)), t(() => upd(ga, 0)), log.splice(0).join(' '))
// Getters and setters reached through computed keys, super and property ops.
const acc = { get [Symbol.toStringTag]() { return 'T' }, get x() { log.push('gx'); return 1 }, set x(v) { log.push('sx' + v) } }
const k = 'x'
acc[k] = 5; acc.x = 6; const r1 = acc[k] + acc.x
console.log(r1, String(acc), log.splice(0).join(' '))
class P { get v() { return 'pv:' + this.n } set v(x) { log.push('pset' + x) } static get sv() { return 'spv' } }
class C extends P { constructor() { super(); this.n = 7 } get v() { return 'c+' + super.v } set v(x) { super.v = x + 1 } m() { return super['v'] } static get sv() { return 's+' + super.sv } }
const c = new C(); c.v = 1
console.log(c.v, c.m(), C.sv, log.splice(0).join(' '))
// Accessors defined with computed names and object spread that reads getters.
const nm = 'dyn'
const o2 = { get [nm]() { return 'd' }, set [nm](v) { log.push('dset' + v) }, get [nm + 2]() { return 'd2' } }
o2.dyn = 3
console.log(o2.dyn, o2.dyn2, JSON.stringify({ ...o2 }), log.splice(0).join(' '))
// Concatenation, bitwise and unary operators on mixed kinds.
function cc(a, b, c) { return `${a}-${b}-${c}` + a + b + c }
console.log(cc(1n, null, ob(3)), cc([1, 2], {}, undefined), t(() => cc(Symbol.iterator, 1, 2)), log.splice(0).join(''))
function bits(a) { return [~a, a | 0, a & 1, a ^ 1, a << 1, a >> 1, a >>> 1, -a, +a].map(s).join(',') }
console.log(bits('12'), bits(ob(6)), bits(null), bits(true), t(() => bits(5n)), t(() => bits(Symbol.iterator)), log.splice(0).join(''))
// Spread calls and construction with iterables that are not arrays.
function args(...xs) { return xs.map(s).join(',') }
class K { constructor(...xs) { this.n = xs.length } }
console.log(args(...'ab', ...new Set([1, 2]), ...[3, , 4]), new K(...new Map([[1, 2]])).n, t(() => args(...5)), t(() => new K(...null)), args(...(function* () { yield 'g' })()))
// Destructuring with getters, holes, generators and rest from iterators.
const src = { get a() { log.push('ga'); return 'A' }, b: 2 }
const { a: da, ...drest } = src
const [g1, , g3 = 'def', ...gr] = (function* () { yield 1; yield 2; yield undefined; yield 4; yield 5 })()
const [h1, ...hr] = 'xyz'
console.log(da, JSON.stringify(drest), g1, g3, gr.join(','), h1, hr.join(','), log.splice(0).join(' '), t(() => { const [z] = 5; return z }), t(() => { const { z } = null; return z }))
// Generators: delegating with return and throw, return in finally and collected rest.
function* inner() { try { yield 1; yield 2 } finally { log.push('inner fin') } }
function* outer() { const r = yield* inner(); return r }
const go = outer(); go.next()
console.log(JSON.stringify(go.return('R')), JSON.stringify(go.next()), log.splice(0).join(' '))
const gt = outer(); gt.next()
console.log(t(() => gt.throw(new Error('thrown'))), log.splice(0).join(' '))
function* fin() { try { yield 1 } finally { return 'override' } }
const gf = fin(); gf.next()
console.log(JSON.stringify(gf.return('x')), JSON.stringify([...fin()]))
const dele = { [Symbol.iterator]() { let i = 0; return { next(v) { log.push('n' + v); return { value: i, done: i++ > 1 } }, return(v) { log.push('r' + v); return { value: 'rv', done: true } }, throw(e) { log.push('t' + e); return { value: 'tv', done: true } } } } }
function* dg() { const r = yield* dele; log.push('res' + r) }
const d1 = dg(); d1.next('a'); d1.next('b')
console.log(JSON.stringify(d1.throw('E')), JSON.stringify(d1.next()), log.splice(0).join(' '))
const d2 = dg(); d2.next()
console.log(JSON.stringify(d2.return('Q')), log.splice(0).join(' '))
const noThrow = { [Symbol.iterator]() { return { next() { return { value: 1, done: false } }, return() { log.push('closed'); return {} } } } }
function* dn() { yield* noThrow }
const d3 = dn(); d3.next()
console.log(t(() => d3.throw('x')), log.splice(0).join(' '))
// Delete, in and instanceof on unusual operands.
const arr2 = [1, 2, 3]
console.log(t(() => delete arr2[1]), arr2.length, 1 in arr2, t(() => delete arr2.length), t(() => { 'use strict'; return delete Object.freeze({ a: 1 }).a }), t(() => 'a' in 5), t(() => ({}) instanceof 5), t(() => ({}) instanceof {}), ({ [Symbol.hasInstance]: () => true }) instanceof Object, t(() => 0 instanceof { [Symbol.hasInstance]: (x) => x === 0 }))
// Spreading into arrays and objects from strings, sets, getters and null.
console.log(JSON.stringify([...'hi', ...new Set([1]), ...[, 2]]), JSON.stringify({ ...'ab', ...null, ...undefined, ...[9], ...src }), log.splice(0).join(' '))
// Powers with half exponents, fused operations on let locals and comparisons used as values.
console.log([0, -0, Infinity, -Infinity, 4, -4, NaN].map((x) => [x ** 0.5, x ** -0.5].map((y) => (Object.is(y, -0) ? '-0' : y)).join('/')).join(' '))
function lets(p, q, r, u) { let a = p, b = q, c = r, d = u; const x = a * b + c; const y = a + b * c; const z = a - b * c; const w = a * b - c; const v = a * b + c * d; return [x, y, z, w, v, a <= b, a >= b, a !== b, a < b, a > b].map(s).join(',') }
console.log(lets(2, 3, 4, 5), lets('2', '3', '4', '5'), lets(ob(1), ob(2), ob(3), ob(4)), t(() => lets(1n, 2n, 3n, 4)), lets(1n, 2n, 3n, 4n), lets('b', 'a', 'c', 'd'), log.splice(0).join(''))
function locOps(p) { let a = p; let b = a - 3; let c = a * 2; let d = a / 4; let e = a % 3; let f = 'abc'[a]; return [b, c, d, e, f].map(s).join(',') }
console.log(locOps(1), locOps('2'), locOps(ob(2)), t(() => locOps(2n)), log.splice(0).join(''))
