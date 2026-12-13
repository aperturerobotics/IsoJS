// known-broken: generator objects are not iterable
function* g() { yield* [1, 2]; yield 3 }
return [...g()]
