const o = []
for (let i = 0; i < 2000; i++) o.push({ id: i, name: 'n' + i, tags: ['a', 'b'], v: i / 2 })
let t = 0
for (let r = 0; r < 5; r++) t += JSON.parse(JSON.stringify(o)).length
return t
