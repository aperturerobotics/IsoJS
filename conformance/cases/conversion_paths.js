const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const j = (x) => JSON.stringify(x)
const log = []
const ob = (n) => ({ valueOf() { log.push('v' + n); return n } })
// Unary, update and binary operators on functions, symbols, objects that convert and BigInts.
const fn = () => 1
const ops = [(a) => -a, (a) => +a, (a) => ~a, (a) => !a, (a) => typeof a, (a) => { let x = a; x++; return x }, (a) => { let x = a; x--; return x }, (a) => { let x = a; return ++x }, (a) => { const o = { p: a }; o.p++; return o.p }, (a) => { const o = [a]; o[0]--; return o[0] }, (a) => a - 1, (a) => 2 * a, (a) => a / 2, (a) => a % 2, (a) => a ** 2, (a) => a & 1, (a) => a << 1, (a) => a < 1, (a) => a >= 1]
for (const v of [fn, Symbol.iterator, ob(3), 4n, '5', null, undefined, [6], { valueOf() { return 7n } }]) console.log(ops.map((f) => { const r = t(() => f(v)); return typeof r === 'bigint' ? r + 'n' : String(r) }).join(' | '))
console.log(log.splice(0).join(''))
// Element reads, writes and deletes whose keys or receivers need conversion.
const ko = { toString() { log.push('ks'); return 'k' } }
const tgt = { k: 1 }
console.log(tgt[ko], (tgt[ko] = 2), tgt[ko]++, delete tgt[ko], tgt.k, log.splice(0).join(''))
console.log(t(() => null[ko]), t(() => { undefined[ko] = 1 }), t(() => { const n = null; n[0]++ }), t(() => { const u = undefined; delete u[ko] }), t(() => ({})[Symbol.iterator]), log.splice(0).join(''))
const arr = [10, 20, 30]
for (let i = 0; i < 2; i++) { arr[i + 1] += ob(1); arr[ob(i)] = arr[i] }
console.log(j(arr), log.splice(0).join(''))
// Iteration where Symbol.iterator, next and return are getters, in spread, for-of, destructuring and Array.from.
const getterIt = (n) => ({
  get [Symbol.iterator]() { log.push('get@@it'); return function () { let i = 0; return { get next() { log.push('get next'); return () => (i < n ? { value: i++, done: false } : { done: true }) }, get return() { log.push('get return'); return () => { log.push('ret'); return {} } } } } }
})
console.log(j([...getterIt(2)]), log.splice(0).join(' '))
for (const v of getterIt(3)) { if (v === 1) break }
console.log(log.splice(0).join(' '))
const [g0] = getterIt(3)
console.log(g0, log.splice(0).join(' '))
console.log(j(Array.from(getterIt(2))), j(new Set(getterIt(2)).size), log.splice(0).join(' '))
console.log(t(() => [...{ get [Symbol.iterator]() { throw new Error('getter threw') } }]), t(() => [...{ [Symbol.iterator]: 5 }]), t(() => [...{ [Symbol.iterator]() { return 5 } }]), t(() => [...{ [Symbol.iterator]() { return { get next() { throw new Error('next getter') } } } }]))
console.log(t(() => { for (const x of { [Symbol.iterator]() { return { next: () => ({ value: 1, done: false }), get return() { throw new Error('ret getter') } } } }) break }), t(() => { const [a] = { [Symbol.iterator]() { return { next: () => ({ value: 1, done: false }), return: 5 } } }; return a }))
function* gen() { yield 1; yield 2 }
const gi = gen()
console.log(j([...gi]), j([...gi]), j([...'a\ud800b']), j([...new Map([[1, 2]]).keys()]), j(Math.max(...getterIt(3))), log.splice(0).join(' '))
// String concatenation with numbers of every form and lone surrogates on either side.
const nums = [0, -0, 1, -1, 0.1, 1e21, 1e-7, 123456789012, -1.5e-10, NaN, Infinity, -Infinity, 2 ** 53, 5e-324, 0.000001, 100, 255.5]
console.log(nums.map((n) => 'x' + n + 'y').join(' '), nums.map((n) => n + '').join(' '), nums.map((n) => `${n}`).join(' '))
let acc = ''
for (const n of nums) acc += n
for (let i = 0; i < 5; i++) acc = i + acc
console.log(acc)
const hi = '\ud83d', lo = '\ude00'
const joined = hi + lo
const parts = ['a' + hi, lo + 'b', hi + 1, 1 + lo, hi + hi, lo + lo, hi + '' + lo, 'x'.repeat(3) + hi]
console.log(joined.length, joined === '\u{1f600}', j(parts), parts.map((p) => p.length).join(','), encodeURIComponent(joined), t(() => encodeURIComponent(hi + 'a')), (hi + lo).codePointAt(0), [...(lo + hi)].length)
let big = ''
for (let i = 0; i < 40; i++) big += i % 2 ? hi : lo
console.log(big.length, [...big].length, big.isWellFormed(), big.toWellFormed().length, j(big.slice(0, 3)))
