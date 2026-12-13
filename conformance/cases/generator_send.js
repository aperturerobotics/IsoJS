// known-broken: generator objects have no next
function* g() { const a = yield; return a }
const it = g()
it.next()
return it.next(5)
