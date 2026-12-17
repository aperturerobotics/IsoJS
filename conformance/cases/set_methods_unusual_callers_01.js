// A Set method as a delegated iterator's return: gen.return(v) passes v
// on through yield* to the delegate's return.
const like = { size: 2, has(v) { return v === 1 || v === 5 }, keys() { return [1, 5][Symbol.iterator]() } }
const show = (r) => r instanceof Set ? [...r].join() : String(r)
const t = new Set([1, 2])
t.next = function () { return { value: 7, done: false } }
t.return = Set.prototype.union
function* g() { yield* { [Symbol.iterator]() { return t } } }
const it = g()
console.log("sync", JSON.stringify(it.next()))
try { const r = it.return(like); console.log("sync return", show(r.value), r.done) } catch (e) { console.log("sync", e.name, e.message) }
const a = new Set([3])
a.next = function () { return Promise.resolve({ value: 8, done: false }) }
a.return = Set.prototype.intersection
async function* ag() { yield* { [Symbol.asyncIterator]() { return a } } }
const ai = ag()
ai.next().then((r) => { console.log("async", JSON.stringify(r)); return ai.return(like) })
  .then((r) => console.log("async return", show(r.value), r.done), (e) => console.log("async", e.name, e.message))
const b = new Set([1])
b.next = function () { return { value: 9, done: false } }
b.return = Set.prototype.difference
async function* sg() { yield* { [Symbol.iterator]() { return b } } }
const si = sg()
si.next().then((r) => { console.log("async sync", JSON.stringify(r)); return si.return(like) })
  .then((r) => console.log("async sync return", show(r.value), r.done), (e) => console.log("async sync", e.name, e.message))
// keys() as a generator, closed when the answer is known early: a plain one
// finishes at once, a finally that yields or throws runs on closing.
const s = new Set([1, 2, 3])
const gl = (body) => ({ size: 1, has() { return false }, keys: body })
const forms = {
  plain: function* () { yield 1; yield 5 },
  yields: function* () { try { yield 1; yield 5 } finally { yield 0 } },
  throws: function* () { try { yield 1; yield 5 } finally { throw new RangeError("closing") } },
  returns: function* () { try { yield 1 } finally { return 4 } },
}
for (const [k, f] of Object.entries(forms)) {
  for (const n of ["isSupersetOf", "isDisjointFrom"]) {
    try { console.log("gen", k, n, s[n](gl(f))) } catch (e) { console.log("gen", k, n, e.name, e.message) }
  }
}
// getOrInsertComputed's callback throwing, or a generator's next as it.
const m = new Map()
try { m.getOrInsertComputed("a", () => { throw new TypeError("no value") }) } catch (e) { console.log("goic", e.name, e.message, m.has("a")) }
const genIt = (function* () { yield 1 })()
try { console.log("goic gen", m.getOrInsertComputed("b", genIt.next.bind(genIt)).value) } catch (e) { console.log("goic gen", e.name, e.message) }
const wm = new WeakMap()
const key = {}
try { wm.getOrInsertComputed(key, () => { throw new SyntaxError("weak") }) } catch (e) { console.log("weak goic", e.name, e.message) }
console.log("weak goic2", wm.getOrInsertComputed(key, () => 3), wm.getOrInsertComputed(key, () => 4))
// An unstarted generator with its own next, closed early: it finishes at once.
const fresh = { size: 1, has() { return false }, keys() { const g = (function* () { yield 0 })(); g.next = () => ({ value: 1, done: false }); return g } }
console.log("fresh", s.isDisjointFrom(fresh), s.isSupersetOf({ ...fresh, keys() { const g = (function* () { yield 0 })(); g.next = () => ({ value: 5, done: false }); return g } }))
