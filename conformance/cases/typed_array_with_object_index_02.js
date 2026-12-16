const o = (n) => ({ valueOf() { console.log("called", n); return n } })
for (const T of [Int16Array, Float64Array, Uint8ClampedArray]) {
  const ta = new T([1, 2, 3, 4, 5])
  console.log(ta.with(o(2), 9).join())
  console.log(ta.with(1, o(7)).join())
  console.log(ta.with({ toString() { return "3" } }, 8).join())
}
