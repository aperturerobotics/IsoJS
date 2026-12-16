const { a, ...r } = { a: 1, b: 2, get c() { return 3 } }
console.log(r)
const { x, ...r2 } = [5, 6]
console.log(r2)
const { ...r3 } = "ab"
console.log(r3)
