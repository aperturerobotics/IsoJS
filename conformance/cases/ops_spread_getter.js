const src = { get a() { return 1 }, b: 2, [Symbol("s")]: 3 }
const o = { ...src }
console.log(o, Object.getOwnPropertySymbols(o).length)
