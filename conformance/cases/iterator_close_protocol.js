const log = []
function mk(n) {
  let i = 0
  return {
    [Symbol.iterator]() { log.push('open'); return this },
    next() { log.push('next'); return i < n ? { value: i++, done: false } : { value: undefined, done: true } },
    return() { log.push('ret'); return {} },
  }
}
for (const x of mk(5)) { if (x === 1) break }
for (const x of mk(5)) { if (x === 0) continue; if (x === 2) break }
function f() { for (const x of mk(5)) { if (x === 1) return x } }
log.push('f' + f())
try { for (const x of mk(5)) { throw new Error('b') } } catch (e) { log.push(e.message) }
const [a, b] = mk(5)
const [c, ...d] = mk(3)
let p, q; [p, , q] = mk(5)
const [] = mk(1)
const [h] = mk(0)
const sp = [...mk(3)]
outer: for (const x of mk(3)) { for (const y of mk(3)) { if (y === 1) continue outer; if (x === 2) break outer } }
try { const [z = (() => { throw new Error('d') })()] = mk(0) } catch (e) { log.push(e.message) }
const errs = []
try { for (const x of 5) {} } catch (e) { errs.push(e.constructor.name + ':' + e.message) }
try { const [x] = {} } catch (e) { errs.push(e.message) }
try { [...{}] } catch (e) { errs.push(e.message) }
try { for (const x of { [Symbol.iterator]() { return { next() { return 1 } } } }) {} } catch (e) { errs.push(e.message) }
try { for (const x of { [Symbol.iterator]() { return { next() { return { done: false } }, return: 5 } } }) { break } } catch (e) { errs.push(e.message) }
try { for (const x of { [Symbol.iterator]() { return { next() { return { done: false } }, return() { return 1 } } } }) { break } } catch (e) { errs.push(e.message) }
try { for (const x of { [Symbol.iterator]() { return 1 } }) {} } catch (e) { errs.push(e.message) }
const arr = [1, 2]; const seen = []
for (const x of arr) { seen.push(x); if (arr.length < 4) arr.push(x * 10) }
const s = []; for (const ch of 'a😀b') s.push(ch)
const ks = []; for (const k in { x: 1, y: 2 }) ks.push(k)
return [log.join(','), a, b, c, d, p, q, h, sp, errs, seen, s, ks]
