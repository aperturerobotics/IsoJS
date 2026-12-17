// finally on a rejection, a cleanup that rejects, and a cleanup whose promise
// fulfills while the original rejected.
const log = (...a) => console.log(...a)
await Promise.reject(new Error("r1")).finally(() => log("f1")).catch(e => log("c1", e.message))
await Promise.resolve(1).finally(() => Promise.reject(new Error("r2"))).catch(e => log("c2", e.message))
await Promise.reject(new Error("r3")).finally(() => Promise.resolve(9)).catch(e => log("c3", e.message))
await Promise.reject(new Error("r4")).finally(() => Promise.reject(new Error("r5"))).catch(e => log("c4", e.message))
log(await Promise.resolve(7).finally(() => Promise.resolve(8)))
