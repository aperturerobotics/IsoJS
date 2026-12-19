// An inline cached write of the array iterators' next, warmed on plain
// objects, must still reach for of, spread, array patterns and Array.from.
const AIP = Object.getPrototypeOf([][Symbol.iterator]())
const orig = AIP.next
function setNext(o, f) { o.next = f }
for (let i = 0; i < 50; i++) setNext({ next: 1 }, i)
for (let i = 0; i < 50; i++) setNext({}, i)
let sum = 0
for (const x of [1, 2, 3]) sum += x
console.log("before", sum)
let calls = 0
setNext(AIP, function () { calls++; return orig.call(this) })
sum = 0
for (const x of [1, 2, 3]) sum += x
console.log("for of", sum, calls)
const [a, b] = [4, 5]
console.log("pattern", a, b, calls)
console.log("spread", [...[6, 7]].length, calls)
console.log("from", Array.from([8, 9]).length, calls)
setNext(AIP, orig)
sum = 0
for (const x of [1, 2]) sum += x
console.log("restored", sum, calls)
