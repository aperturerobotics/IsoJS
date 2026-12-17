class B { constructor() { this.a = 0; this.b = 1; Object.defineProperty(this, 'x', {value: 1, writable: false, enumerable: false, configurable: true}) } }
class D extends B { x = 2 }
try { let d = new D(); console.log(d.x, Object.keys(d).join(), JSON.stringify(Object.getOwnPropertyDescriptor(d, 'x'))) } catch (e) { console.log(e.name, e.message) }
for (const n of [3, 6, 12, 24, 40]) {
  let o = {}
  for (let i = 0; i < n; i++) o['p' + i] = i
  Object.defineProperty(o, 'acc', {get() { return 'g' }, enumerable: true, configurable: true})
  o.after = 1
  console.log(n, Object.keys(o).slice(-3).join(), o.acc)
  let q = {}
  for (let i = 0; i < n; i++) q['p' + i] = i
  let r = Object.assign(q, {get z() { return 'z' }}); console.log(r.z)
}
let e = Object.create(null); console.log(Object.keys(e).length, JSON.stringify(e))
for (const n of [1, 3, 6, 12]) { let o = {}; for (let i = 0; i < n; i++) o['p' + i] = i; for (let i = 0; i < n; i++) delete o['p' + i]; console.log(n, JSON.stringify(o), Object.keys(o).length); for (let k in o) console.log(k); o.z = 1; console.log(JSON.stringify(o)) }
console.log(JSON.stringify(JSON.parse('{}')), Object.keys(JSON.parse('{"a":{}}').a))
let big = '{' + Array.from({length: 70}, (_, i) => '"k' + i + '":' + i).join(',') + '}'
let o = JSON.parse(big); console.log(Object.keys(o).length, o.k69)
let o2 = JSON.parse('[' + big + ',' + big + ']'); console.log(o2[1].k5)
for (const [n, f] of [['Object', Object], ['max', Math.max], ['Promise', Promise], ['parse', JSON.parse], ['Array', Array], ['Map', Map], ['from', Array.from], ['Symbol', Symbol], ['String', String], ['Number', Number]]) {
  try { const o = {...f}; console.log(n, JSON.stringify(o), Object.keys(o).length) } catch (e) { console.log(n, e.name, e.message) }
  try { const o = Object.assign({}, f); console.log(n, Object.keys(o).length) } catch (e) { console.log(n, e.name, e.message) }
}
console.log(delete Math.nope, delete JSON.nope, Object.keys(Math).length)
