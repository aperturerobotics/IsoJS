"use strict"
function recv() { return this === undefined ? "undef" : typeof this }
function outer() {
  const s = recv
  return [s(), recv(), (() => recv())(), (() => s())()]
}
console.log(outer().join(" "))
let n = 0
const inc = (k) => { n += k; return n }
for (let i = 0; i < 5; i++) inc(i)
console.log(n)
const maybe = null
console.log(maybe?.(1))
let g = (a, b) => a + b
console.log(g(g(1, 2), g(3, 4)))
function rec(k) { return k ? rec(k - 1) + 1 : 0 }
console.log(rec(30))
