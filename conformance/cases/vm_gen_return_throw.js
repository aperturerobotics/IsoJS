function* g() { try { yield 1; yield 2 } finally { console.log("fin") } }
const a = g()
console.log(a.next(), a.return(9), a.next())
const b = g()
b.next()
try { b.throw(new Error("x")) } catch (e) { console.log(e.message) }
const c = g()
console.log(c.return(5), c.next())
try { g().throw(7) } catch (e) { console.log(e) }
