// An uncaught thrown boolean ends the run with its value.
async function f(v) { await null; throw v }
async function g(v) { try { await f(v) } catch (e) { throw e } }
g(Symbol.iterator).catch((e) => console.log(typeof e))
g(false).catch((e) => console.log(typeof e))
Promise.reject(true).then(null, (e) => { throw e }).catch((e) => console.log(e))
throw true
