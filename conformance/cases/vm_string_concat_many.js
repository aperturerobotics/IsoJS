let s = ""
for (let i = 0; i < 50; i++) s += i
const parts = ["a", 1, null, undefined, true, {}, [1, 2]]
let t = ""
for (const p of parts) t = t + p
console.log(s.length, t, "a" + "b" + 1 + 2 + "c")
