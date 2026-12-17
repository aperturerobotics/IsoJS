// More than 512 distinct first keys under the root shape: past the root
// transition cap new objects fall back to dictionaries and keep working.
let total = 0
for (let i = 0; i < 700; i++) { const o = {}; o["root" + i] = i; o.next = i + 1; total += o["root" + i] + o.next + Object.keys(o).length }
console.log("roots", total)
const last = {}; last.root699 = 1; last.tail = 2
console.log(JSON.stringify(last), Object.keys(last))
