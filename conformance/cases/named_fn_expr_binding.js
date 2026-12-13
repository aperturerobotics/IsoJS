// known-broken: named function expressions do not bind their name
const f = function g() { return typeof g }
return f()
