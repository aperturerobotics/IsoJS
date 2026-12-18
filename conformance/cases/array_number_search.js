// includes and indexOf with number targets over dense, holey, mixed and
// sparse arrays.
const show = (label, x) => console.log(label, JSON.stringify(x))
const mixed = [1, "1", 2, null, undefined, NaN, -0, true, { valueOf() { return 3 } }, 3, Infinity]
for (const t of [1, 2, 3, 0, -0, NaN, Infinity, -Infinity, 4, 1.5]) {
  show("mixed " + Object.is(t, -0) + " " + t, [mixed.includes(t), mixed.indexOf(t), mixed.lastIndexOf(t)])
}
const holes = [, 1, , 2, , NaN]
show("holes", [holes.includes(1), holes.indexOf(2), holes.includes(NaN), holes.indexOf(NaN), holes.includes(undefined), holes.indexOf(undefined)])
const nums = [5, 6, 7, 5, 6, 7]
for (const from of [undefined, 0, 1, 3, 5, 6, 10, -1, -2, -6, -100, 2.7, NaN, "2", Infinity, -Infinity]) {
  show("from " + from, [nums.includes(5, from), nums.indexOf(5, from), nums.includes(7, from), nums.indexOf(7, from)])
}
const sparse = [1, 2, 3]
sparse[2 ** 31] = 9
sparse[2 ** 31 + 5] = NaN
// A reference engine's indexOf walks every index up to a far element, so
// only includes reaches past the items.
show("sparse", [sparse.includes(9), sparse.includes(NaN), sparse.includes(2), sparse.indexOf(2), sparse.includes(4)])
show("empty", [[].includes(0), [].indexOf(0), [0].includes(-0), [-0].indexOf(0)])
const big = []
for (let i = 0; i < 1000; i++) big.push(i * 0.5)
show("big", [big.includes(499.5), big.indexOf(250), big.includes(500), big.indexOf(-1)])
