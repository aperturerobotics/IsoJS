const log = []
const tick = (n) => { let p = Promise.resolve(); for (let i = 0; i < n; i++) p = p.then(() => log.push('t' + i)); return p }
async function run(name, f) { const t = tick(12); await f(); log.push(name + ' done'); await t }
await run('forawait-sync', async () => { for await (const x of [1, Promise.resolve(2)]) log.push('v' + x) })
await run('forawait-gen', async () => { async function* g() { yield 1; yield 2 } for await (const x of g()) log.push('g' + x) })
await run('yieldstar', async () => { async function* g() { yield* [1, 2] } for await (const x of g()) log.push('s' + x) })
await run('return-await', async () => { async function* g() { try { yield 1 } finally { await null; log.push('fin') } } const it = g(); await it.next(); log.push(JSON.stringify(await it.return(3))) })
await run('break', async () => { async function* g() { try { yield 1; yield 2 } finally { log.push('gfin') } } for await (const x of g()) { break } })
let e; try { [...(async function* () {})()] } catch (x) { e = x.message } log.push(e)
async function* g5() { const x = yield; log.push('x=' + x) }
const i5 = g5(); await i5.next('a'); await i5.next('b')
async function* g6() { yield* (async function* () { const r = yield 1; log.push('inner got ' + r); return 'ir' })() }
const i6 = g6(); await i6.next(); log.push(JSON.stringify(await i6.next('pass')))
const i7 = g6(); await i7.next(); log.push(JSON.stringify(await i7.return('early')))
async function* g8() { try { yield 1 } catch (e) { log.push('g8 ' + e); return 'handled' } }
const i8 = g8(); log.push(JSON.stringify([await i8.next(), await i8.throw('err')]))
async function* g9() { yield 1 }
const i9 = g9(); log.push(i9[Symbol.asyncIterator]() === i9, Object.getPrototypeOf(g9) === Object.getPrototypeOf(async function* () {}))
log.push(typeof Object.getPrototypeOf(g9).prototype.next)
return log
