// A for of loop over an iterator whose next is a plain closure runs next
// as a frame of the loop. A next that throws or returns a primitive fails
// the step without closing the iterator, done and value getters run, and
// break, a throw in the body or a return closes it.
const log = []
function mk(n, opts = {}) {
  let i = 0
  return { [Symbol.iterator]() { return this }, next() { if (opts.throwAt === i) throw new Error('boom' + i); if (opts.prim === i) return 5; i++; if (opts.getter && i === 2) return { get done() { log.push('done-get'); return false }, get value() { log.push('val-get'); return 'g' } }; return i <= n ? { value: i, done: false } : { value: 'end', done: true } }, return() { log.push('return called'); return {} } }
}
let s = 0
for (const x of mk(5)) s += x
log.push('sum ' + s)
try { for (const x of mk(5, { throwAt: 3 })) log.push('x' + x) } catch (e) { log.push('caught ' + e.message) }
try { for (const x of mk(5, { prim: 2 })) log.push('p' + x) } catch (e) { log.push('caught ' + e.constructor.name) }
for (const x of mk(3, { getter: true })) log.push('v ' + x)
for (const x of mk(5)) { if (x === 2) break; log.push('b' + x) }
try { for (const x of mk(5)) { if (x === 2) throw new Error('body'); } } catch (e) { log.push('caught ' + e.message) }
for (const a of mk(2)) for (const b of mk(2)) log.push(a + ':' + b)
const arrowIt = { [Symbol.iterator]() { let k = 0; return { next: () => k < 3 ? { value: k++, done: false } : { done: true } } } }
for (const x of arrowIt) log.push('a' + x)
function* g() { yield 1; yield 2 }
const genNext = { [Symbol.iterator]() { const it = g(); return { next: it.next.bind(it) } } }
for (const x of genNext) log.push('gn' + x)
function rec(d) { const it = { [Symbol.iterator]() { let k = 0; return { next() { if (k++ < 1 && d > 0) rec(d - 1); return { value: d, done: k > 1 } } } } }; let t = 0; for (const x of it) t += x; return t }
log.push('rec ' + rec(50))
function deep(d) { const it = { [Symbol.iterator]() { let k = 0; return { next() { return k++ < 1 ? { value: deep(d + 1), done: false } : { done: true } } } } }; for (const x of it) return x; return d }
try { deep(0); log.push('no overflow') } catch (e) { log.push('deep ' + e.constructor.name) }
function f() { for (const x of mk(5)) { if (x === 3) return x } }
log.push('ret ' + f())
label: for (const a of mk(3)) { for (const b of mk(3)) { if (b === 2) continue label; log.push('L' + a + b) } }
console.log(log.join('\n'))
