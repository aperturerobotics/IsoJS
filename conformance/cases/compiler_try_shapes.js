try { throw 1 } catch { console.log("c") }
try { } finally { console.log("f") }
function f() { try { return 1 } finally { console.log("ff") } }
console.log(f())
