const log = []
async function* a1() { yield 1; yield await Promise.resolve(2) }
async function* a2() { yield* a1(); yield* [3, Promise.resolve(4)]; return 5 }
const out = []
for await (const x of a2()) out.push(x)
const it = a2(); const steps = [await it.next(), await it.return(7), await it.next()]
const ag = { [Symbol.asyncIterator]() { let i = 0; return { next() { return Promise.resolve({ value: i, done: i++ > 1 }) } } } }
const out2 = []
for await (const x of (async function* () { yield* ag })()) out2.push(x)
let e1; try { for await (const x of (async function* () { yield* 5 })()) {} } catch (e) { e1 = e.message }
return [out, steps, out2, e1]
