// ! and typeof answer before the conversions of the other unary operators,
// typeof reuses one interned string per result, and == and != on two numbers
// take the number path. These run in callbacks, outside any hot loop.
const not = x => !x
const type = x => typeof x
const eq = (a, b) => a == b
const ne = (a, b) => a != b
const seq = (a, b) => a === b
class K {}
const vals = [undefined, null, true, false, 0, -0, 1, NaN, Infinity, "", "0", "a", 1n, 0n, Symbol.iterator, {}, [], [0], () => 1, K, Math, new Map(), { valueOf() { return 1 } }]
const out = []
for (const x of vals) out.push(`${not(x) ? 1 : 0}${type(x)}`)
out.push(typeof undeclaredName, typeof console, typeof Math.max)
const nums = [0, -0, 1, -1, 2.5, NaN, Infinity, -Infinity]
for (const a of nums) out.push(nums.map(b => `${eq(a, b) ? 1 : 0}${ne(a, b) ? 1 : 0}${seq(a, b) ? 1 : 0}`).join(""))
const mixed = [null, undefined, "1", "", true, false, 1n, [1], { valueOf() { return 1 } }]
for (const a of mixed) out.push([1, 0, null, "1"].map(b => `${eq(a, b) ? 1 : 0}${ne(b, a) ? 1 : 0}`).join(""))
out.push(type("x") === "string", type(1) === type(2), [1, 2, 3].filter(x => typeof x == "number").length)
console.log(out.join(" "))
