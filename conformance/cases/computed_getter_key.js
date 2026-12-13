let x = 0
const o = { get [`k${++x}`]() { return x } }
return [Object.keys(o), o.k1]
