// Shape table caps: more root keys, longer key lists, more children of one
// shape and more shapes than the table holds. Each object keeps working.
const sum = (o) => Object.keys(o).length
let total = 0
for (let i = 0; i < 600; i++) { const o = {}; o["root" + i] = i; total += sum(o) }
console.log("roots", total)
const long = {}
for (let i = 0; i < 80; i++) long["p" + i] = i
console.log("long", sum(long), long.p0, long.p79, Object.keys(long)[70])
let kids = 0
for (let i = 0; i < 40; i++) { const o = { a: 1 }; o["b" + i] = i; kids += o["b" + i] }
console.log("children", kids)
let chains = 0
for (let i = 0; i < 300; i++) {
  const o = {}
  for (let j = 0; j < 20; j++) o["c" + i + "_" + j] = j
  chains += sum(o)
}
console.log("chains", chains)
const flagged = []
for (let i = 0; i < 200; i++) {
  const o = {}
  for (let j = 0; j < 30; j++) Object.defineProperty(o, "f" + i + "_" + j, { value: j, enumerable: j % 2 === 0, writable: true, configurable: true })
  flagged.push(sum(o))
}
console.log("flagged", flagged.reduce((a, b) => a + b))
const late = {}
late.z = 1
late.y = 2
console.log("late", JSON.stringify(late))
