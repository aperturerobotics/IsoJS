console.table({get r() { return 1 }, s: 2})
const o = {}
Object.defineProperty(o, 'x', {get() { return 3 }, enumerable: true})
console.table(o)
console.table({a: {get q() { return 1 }}})
