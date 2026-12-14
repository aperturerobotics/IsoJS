const m = new Map()
m.set('1', 'str').set(1, 'num').set(1n, 'big').set(NaN, 'nan').set(-0, 'zero')
const o = {}
m.set(o, 'obj').set(true, 'bool').set(null, 'null').set(undefined, 'undef')
const r = [m.get('1'), m.get(1), m.get(1n), m.get(NaN), m.get(0), m.get(o), m.get(true), m.get(null), m.get(undefined), m.size]
m.delete('1')
r.push(m.has('1'), m.has(1), m.get('1'))
m.set('1', 'again')
r.push([...m.keys()].map(String).join(','))
for (let i = 0; i < 40; i++) m.set('k' + i, i)
for (let i = 0; i < 40; i++) if (i % 4) m.delete('k' + i)
for (const k of [...m.keys()]) if (typeof k === 'string' && k[0] === 'k' && k !== 'k0') m.delete(k)
r.push(m.size, m.get('k0'), m.get('1'), m.get(1n))
const s = new Set(['a', 'a', 'b', 2, '2'])
r.push(s.size, s.has('2'), s.has(2))
m.clear()
r.push(m.size, m.get(1))
r.push('k' + -0, 'k' + 3.5, 'k' + 1e21, 'k' + -7, 'x' + 9007199254740991)
return r
