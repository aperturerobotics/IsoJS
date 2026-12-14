const r = []
const calls = []
const a = [5, 1, 4, 2, 3, 1, 9, 0]
a.sort((x, y) => { calls.push(x + '' + y); return x - y })
r.push(a.join(','), calls.join(' '))
const stable = [{ k: 1, i: 0 }, { k: 0, i: 1 }, { k: 1, i: 2 }, { k: 0, i: 3 }, { k: 1, i: 4 }]
r.push(stable.sort((x, y) => x.k - y.k).map(o => o.i).join(','))
r.push([3, 1, 2, 5, 4].sort(() => NaN).join(','))
r.push([3, 1, 2, 5, 4].sort(() => 1).join(','))
r.push([3, 1, 2, 5, 4].sort(() => -1).join(','))
r.push([3, undefined, 1, , 2].sort((x, y) => y - x).join(','))
const t = [4, 3, 2, 1]
try { t.sort((x, y) => { if (x === 2 || y === 2) throw new Error('stop'); return x - y }) } catch (e) { r.push(e.message, t.join(',')) }
r.push([10, 9, 8].toSorted((x, y) => ({ valueOf() { return x - y } })).join(','))
return r
