const out = []
const t = (f) => { try { out.push(JSON.stringify(f())) } catch (e) { out.push(e.name + ':' + e.message) } }
const custom = { *[Symbol.iterator]() { yield 1; yield 2 } }
t(() => Array.from(custom))
t(() => Array.from('a😀'))
t(() => Math.sumPrecise ? Math.sumPrecise(custom) : 'none')
t(() => Object.fromEntries(5))
t(() => Object.fromEntries({ *[Symbol.iterator]() { yield ['a', 1] } }))
t(() => new Map(5))
t(() => [...new Map(custom.constructor === Object ? [[1, 2]] : [])])
t(() => new Set(custom).size)
t(() => new AggregateError(5))
t(() => new AggregateError(custom).errors)
t(() => Object.groupBy(5, x => x))
t(() => Object.groupBy(custom, x => x))
const m = new Map([[1, 2], [3, 4]]); const it = m.keys(); it.next()
t(() => Array.from(it))
t(() => Array.from({ length: 2, 0: 'x' }))
return out
