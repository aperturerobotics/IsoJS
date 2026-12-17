function f() { return Promise.any([]) }
f().catch(e => console.log("any", JSON.stringify(e.stack)))
let res
const p = new Promise(r => { res = r })
res(p)
p.catch(e => console.log("cycle", JSON.stringify(e.stack)))
const q = Promise.resolve().then(() => q)
q.catch(e => console.log("cycle2", JSON.stringify(e.stack)))
Promise.all([Promise.reject(5)]).catch(e => console.log("val", e))
await null; await null; await null; await null
