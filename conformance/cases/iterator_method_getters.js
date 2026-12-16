const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const j = (x) => JSON.stringify(x)
const log = []
// An iterator whose next, throw and return are getters, delegated to by yield* from sync and async generators.
const inner = (n, extra = {}) => {
  let i = 0
  const it = {
    get next() { log.push('get next'); return (v) => { log.push('next ' + v); return { value: i, done: i++ >= n } } },
    get throw() { log.push('get throw'); return 'throw' in extra ? extra.throw : (e) => { log.push('throw ' + e); return { value: 'caught', done: true } } },
    get return() { log.push('get return'); return 'return' in extra ? extra.return : (v) => { log.push('return ' + v); return { value: 'r' + v, done: true } } },
  }
  return { [Symbol.iterator]: () => it, [Symbol.asyncIterator]: () => it }
}
function* g(src) { const r = yield* src; log.push('got ' + r); return r }
const a = g(inner(3))
console.log(j([a.next('x'), a.next('y'), a.return('R'), a.next()]), log.splice(0).join(', '))
const b = g(inner(3))
b.next()
console.log(j(b.throw('E')), log.splice(0).join(', '))
const c = g(inner(3, { throw: undefined }))
c.next()
console.log(t(() => c.throw('E2')), log.splice(0).join(', '))
const d = g(inner(3, { return: null }))
d.next()
console.log(j(d.return('RR')), log.splice(0).join(', '))
const e = g(inner(3, { return: 5 }))
e.next()
console.log(t(() => e.return('x')), log.splice(0).join(', '))
const f = g(inner(3, { throw: 7 }))
f.next()
console.log(t(() => f.throw('x')), log.splice(0).join(', '))
const h = g(inner(3, { throw: Math.max }))
h.next()
console.log(t(() => h.throw(4)), log.splice(0).join(', '))
async function* ag(src) { const r = yield* src; log.push('agot ' + r); return r }
// Async iteration opened through a Symbol.asyncIterator getter, and closed through a return getter.
const viaGetter = { get [Symbol.asyncIterator]() { log.push('get @@asyncIterator'); return () => inner(2)[Symbol.asyncIterator]() } }
const closer = (ret) => ({ [Symbol.asyncIterator]() { return { next: () => ({ value: 1, done: false }), get return() { log.push('get close'); return ret } } } })
async function main() {
  const x = ag(inner(3))
  const out = [await x.next('x'), await x.next('y'), await x.return('R')]
  const y = ag(inner(3))
  await y.next(); out.push(await y.throw('E'))
  const z = ag(inner(3, { return: Math.min }))
  await z.next(); out.push(await z.return(3).catch((er) => er.name))
  console.log(j(out), log.splice(0).join(', '))
  const vals = []
  try { for await (const v of viaGetter) vals.push(v) } catch (er) { vals.push('A ' + er.name + ': ' + er.message) }
  try { for await (const v of closer(() => { log.push('closed'); return {} })) { vals.push(v); break } } catch (er) { vals.push('B ' + er.name) }
  try { for await (const v of closer(undefined)) { vals.push(v); break } } catch (er) { vals.push('C ' + er.name) }
  try { for await (const v of closer(5)) { vals.push(v); break } } catch (er) { vals.push(er.name + ': ' + er.message) }
  try { for await (const v of closer(Math.max)) { vals.push(v); break } } catch (er) { vals.push('D ' + er.name + ': ' + er.message) }
  console.log(j(vals), log.splice(0).join(', '))
}
await main()
