// Comparisons in code without a loop run in the main dispatch loop, where
// > and >= swap their operands into < and <=, and !== negates ===. These
// cover every number pair kind and the fallbacks for other operands.
const lt = (a, b) => a < b
const le = (a, b) => a <= b
const gt = (a, b) => a > b
const ge = (a, b) => a >= b
const eq = (a, b) => a === b
const ne = (a, b) => a !== b
const ops = [lt, le, gt, ge, eq, ne]
const nums = [0, -0, 1, -1, 2.5, NaN, Infinity, -Infinity]
const out = []
for (const a of nums) {
  for (const b of nums) out.push(ops.map(f => f(a, b) ? 1 : 0).join(""))
}
const others = ["10", "9", "a", "", null, undefined, true, 1n, [2], { valueOf() { return 3 } }]
for (const a of others) {
  for (const b of [3, "3", NaN]) {
    out.push(ops.map(f => f(a, b) ? 1 : 0).join("") + ops.map(f => f(b, a) ? 1 : 0).join(""))
  }
}
const order = []
const tag = (name, v) => ({ valueOf() { order.push(name); return v } })
out.push(gt(tag("a", 2), tag("b", 1)), ge(tag("c", 1), tag("d", 1)))
out.push([3, 1, 2].filter(x => x > 1).join(), [3, 1, 2].some(x => x >= 3))
console.log(out.join(" "))
console.log(order.join(""))
