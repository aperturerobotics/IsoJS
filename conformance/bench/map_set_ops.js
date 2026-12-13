const m = new Map()
for (let i = 0; i < 50000; i++) m.set('k' + i, i)
let s = 0
for (let i = 0; i < 50000; i += 3) s += m.get('k' + i)
return [m.size, s]
