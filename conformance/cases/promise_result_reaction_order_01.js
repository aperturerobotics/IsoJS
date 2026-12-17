async function f() { await null; throw 7 }
f().catch(e => console.log("f", e))
Promise.reject(1).catch(e => console.log("t", e))
