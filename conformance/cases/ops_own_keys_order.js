const o = { b: 1, 2: 1, a: 1, 1: 1, [Symbol("s")]: 1 }
console.log(Reflect.ownKeys(o).length, Object.keys(o))
