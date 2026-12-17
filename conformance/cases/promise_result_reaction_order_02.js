async function f() { await null; throw 7 }
f().then(null, e => console.log("f", e))
Promise.reject(1).then(null, e => console.log("t", e))
