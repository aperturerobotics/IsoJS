const rs = []
for (let i = 0; i < 2000; i++) rs.push({ id: i, name: "n" + i, score: i % 97, tag: i % 3, active: i % 2 === 0 })
let t = 0
for (let r = 0; r < 100; r++) for (const o of rs) { if (o.active) t += o.score + o.tag; else t -= o.id & 3 }
return t
