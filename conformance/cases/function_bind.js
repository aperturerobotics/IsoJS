// known-broken: Function.prototype.bind missing
function f(a, b) { return a + b }
const b = f.bind(null, 1)
return [b(2), b.length]
