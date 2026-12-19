// A class field defined on a returned this that is the array iterators'
// prototype replaces next, and iteration must see it.
const AIP = Object.getPrototypeOf([][Symbol.iterator]())
const orig = AIP.next
let calls = 0
class Base { constructor(o) { return o } }
class Swap extends Base { next = function () { calls++; return orig.call(this) } }
let sum = 0
for (const x of [1, 2]) sum += x
console.log("before", sum, calls)
new Swap(AIP)
sum = 0
for (const x of [1, 2, 3]) sum += x
console.log("after", sum, calls)
console.log("spread", [...[4, 5]].length, calls)
