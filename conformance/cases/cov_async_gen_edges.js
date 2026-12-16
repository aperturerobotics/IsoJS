const log = (...a) => console.log(...a)
async function* g() { try { yield 1; yield Promise.resolve(2); yield 3 } finally { log("cleanup"); await null } }
const it = g()
it.next().then(v => log("n1", v))
it.next().then(v => log("n2", v))
it.return(9).then(v => log("r", v))
it.next().then(v => log("n3", v))
it.throw(new Error("late")).catch(e => log("t", e.message))
async function* h() { yield* [1, 2] ; return 5 }
const h1 = h()
Promise.all([h1.next(), h1.next(), h1.next(), h1.next()]).then(v => log("h", JSON.stringify(v)))
async function* k() { const x = yield 1; log("got", x); throw new Error("k") }
const k1 = k()
k1.next("a").then(v => log("k1", v)); k1.next("b").catch(e => log("k2", e.message)); k1.next().then(v => log("k3", v))
const k2 = k()
k2.return(Promise.reject(new Error("rr"))).catch(e => log("ret rej", e.message))
const k3 = k()
k3.throw(new Error("before")).catch(e => log("throw before start", e.message))
async function* m() { yield 1 }
const m1 = m()
m1.return({ then(r) { r("thenable ret") } }).then(v => log("m", v))
;(async () => { for await (const x of [Promise.resolve(1), 2]) log("fa", x); try { for await (const x of { [Symbol.asyncIterator]() { return { next() { return 5 } } } }) {} } catch (e) { log(e.name, e.message) } })()
