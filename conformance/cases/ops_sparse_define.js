const a = []
a[100000] = 1
a[5] = 2
Object.defineProperty(a, 7, { value: 3, enumerable: true })
console.log(a.length, Object.keys(a))
