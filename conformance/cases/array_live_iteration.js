const r = []
const a = [1, 2]
for (const x of a) { r.push(x); if (x < 4) a.push(x + 2) }
const b = [1, 2, 3, 4]
for (const x of b) { r.push(x); b.length = 2 }
const c = [5, , 7]
for (const x of c) r.push(x)
const d = [8]
d[5] = 9
for (const x of d) r.push(x)
const e = [10, 11, 12]
for (const x of e) { r.push(x); e[1] = 13 }
let n = 0
for (const x of [[1, 2], [3]]) for (const y of x) n += y
r.push(n)
return r
