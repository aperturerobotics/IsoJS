function* g() { try { yield 1 } finally { yield 2; console.log("after") } }
const a = g()
console.log(a.next(), a.return(9), a.next(), a.next())
