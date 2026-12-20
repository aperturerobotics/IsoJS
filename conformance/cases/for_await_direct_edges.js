// for await over an async generator through its intrinsic next: answers at
// once and later, throws, breaks, job order, self requests, delegation,
// a replaced next and recursion.
const log = []
const tick = (tag) => Promise.resolve().then(() => log.push('tick ' + tag))

async function* plain() { yield 1; yield 2; return 3 }
async function* later() { await null; yield 'a'; await tick('mid'); yield 'b' }
async function* throwsNow() { yield 1; throw new Error('now') }
async function* throwsLater() { yield 1; await null; throw new Error('later') }
async function* closes() {
  try { yield 1; yield 2 } finally { log.push('closed') }
}
let selfRef
async function* selfAsk() {
  const p = selfRef.next()
  p.then((r) => log.push('self ' + JSON.stringify(r)))
  yield 'x'
  yield 'y'
}
async function* outer() { yield 0; yield* plain(); yield* later(); yield 9 }
async function* deep(n) {
  if (n > 0) for await (const v of deep(n - 1)) yield v + 1
  else yield 0
}

async function main() {
  for await (const v of plain()) log.push('plain ' + v)
  tick('a')
  for await (const v of later()) { log.push('later ' + v); tick(v) }
  try { for await (const v of throwsNow()) log.push('tn ' + v) } catch (e) { log.push('caught ' + e.message) }
  try { for await (const v of throwsLater()) log.push('tl ' + v) } catch (e) { log.push('caught ' + e.message) }
  for await (const v of closes()) { log.push('closes ' + v); break }
  selfRef = selfAsk()
  for await (const v of selfRef) log.push('selfAsk ' + v)
  for await (const v of outer()) log.push('outer ' + v)
  let top = 0
  for await (const v of deep(150)) top = v
  log.push('deep ' + top)
  const proto = Object.getPrototypeOf(plain.prototype)
  const orig = proto.next
  proto.next = function (x) { log.push('patched next'); return orig.call(this, x) }
  for await (const v of plain()) log.push('patched ' + v)
  proto.next = orig
  const g = plain()
  const it = { [Symbol.asyncIterator]() { return g } }
  const first = await g.next()
  log.push('first ' + first.value)
  for await (const v of it) log.push('rest ' + v)
  for await (const v of g) log.push('after ' + v)
  const loop = async (tag, gen) => { for await (const v of gen) log.push(tag + v) }
  await Promise.all([loop('A', plain()), loop('B', later()), loop('C', closes())])
}
main().then(() => console.log(log.join('\n')), (e) => console.log('fail', e))
