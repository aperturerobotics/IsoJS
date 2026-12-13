const f = Object.freeze({ a: 1 })
f.a = 2
return [f.a, Object.isFrozen(f)]
