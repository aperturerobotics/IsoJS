const a = [1, 2]
a[5] = 6
console.log(a, a.length)
const b = [1]
Object.defineProperty(b, 3, { value: 4 })
console.log(b.length)
