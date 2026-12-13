const out = []
const a = [1, , 3]
out.push(1 in a, a.hasOwnProperty(1), Object.hasOwn(a, 1), a[1], JSON.stringify(a), String(a))
out.push(Object.getOwnPropertyDescriptor(a, 1) === undefined, Object.entries(a).length, [...a].length, a.indexOf(undefined), a.includes(undefined))
const m = []; a.forEach((x, i) => m.push(i)); out.push(m.join(','))
out.push(a.map(x => 2).length, JSON.stringify(a.map(x => 2)), a.filter(() => true).length)
const b = []; b[3] = 1; out.push(b.length, 0 in b, Object.keys(b).join(','))
const c = [1, 2, 3]; delete c[1]; out.push(1 in c, c.length, JSON.stringify(c))
const d = [, ]; out.push(d.length, 0 in d)
const e = new Array(2); out.push(e.length, 0 in e)
const f = [1, , 3]; f.length = 5; out.push(4 in f, f.length)
out.push(a.some(x => x === undefined), a.every(x => x !== undefined), a.reduce((s, x) => s + x, 0))
const g = [1, , 3]; out.push(g.sort().length, 1 in g.sort(), JSON.stringify([, 1].sort()))
out.push(JSON.stringify(Array.from(a)), JSON.stringify(a.slice()), 1 in a.slice(), 1 in a.concat())
for (const k in a) out.push('k' + k)
return out
