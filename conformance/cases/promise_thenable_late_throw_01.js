// A thenable whose then resolves and then throws: the throw is ignored.
const t = { then(res) { res(1); throw new Error("late") } }
console.log(await t)
const u = { then(res, rej) { rej(new Error("first")); throw new Error("second") } }
try { await u } catch (e) { console.log(e.message) }
console.log(await new Promise(r => r(t)))
