const msg = f => { try { f(); return 'ok' } catch (e) { return e.constructor.name + ': ' + e.message } }
const f = Object.freeze({ a: 1, n: { b: 1 } })
const arr = Object.freeze([1, 2])
const s = Object.seal({ a: 1 })
const p = Object.preventExtensions({ a: 1 })
const out = [
  msg(() => { f.a = 2 }),
  msg(() => { f.c = 3 }),
  msg(() => { delete f.a }),
  msg(() => { f.n.b = 2 }),
  msg(() => { arr[0] = 9 }),
  msg(() => { arr.push(3) }),
  msg(() => { arr.length = 0 }),
  msg(() => { s.a = 2 }),
  msg(() => { s.b = 2 }),
  msg(() => { delete s.a }),
  msg(() => { p.b = 1 }),
  msg(() => { delete p.a }),
]
return [out, f.a, f.n.b, arr, s.a, 'a' in p,
  Object.isFrozen(f), Object.isSealed(f), Object.isExtensible(f),
  Object.isFrozen(s), Object.isSealed(s), Object.isFrozen(p), Object.isExtensible(p),
  Object.isFrozen(Object.preventExtensions({})), Object.isFrozen(1)]
