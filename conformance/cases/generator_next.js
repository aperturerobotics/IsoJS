// known-broken: generator objects have no next
function* g() { yield 1; yield 2 }
const it = g()
return [it.next(), it.next(), it.next()]
