const a = [1, 2, 3]
a.length = 1
console.log(a)
try { a.length = -1 } catch (e) { console.log(e.name) }
const o = { length: 2, 0: "a", 1: "b" }
console.log(Array.prototype.join.call(o))
