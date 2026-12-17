// Combinators whose later inputs settle after the result already has.
const log = (...a) => console.log(...a)
log(await Promise.race([1, 2, Promise.reject(new Error("late"))]))
log(await Promise.any([Promise.reject(1), 2, 3]))
log(await Promise.race([Promise.reject(new Error("first")), 2]).catch(e => e.message))
log(await Promise.all([Promise.reject(new Error("a")), Promise.reject(new Error("b"))]).catch(e => e.message))
const t = { then(res) { res(5); res(6) } }
log(await Promise.race([t, 7]))
let r1, r2
const p = new Promise((res, rej) => { r1 = res; r2 = rej })
r1(Promise.resolve(3)); r2(new Error("ignored")); r1(4)
log(await p)
