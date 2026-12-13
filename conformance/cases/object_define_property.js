const msg = f => { try { f(); return 'ok' } catch (e) { return e.constructor.name + ': ' + e.message } }
const o = {}
Object.defineProperty(o, 'x', { value: 1 })
let hidden = 0
Object.defineProperty(o, 'g', { get() { return hidden }, set(v) { hidden = v * 2 }, enumerable: true, configurable: true })
o.g = 5
const out = [
  msg(() => { o.x = 2 }),
  msg(() => Object.defineProperty(o, 'x', { value: 2 })),
  msg(() => Object.defineProperty(o, 'x', { value: 1 })),
  msg(() => Object.defineProperty(o, 'x', { enumerable: true })),
  msg(() => Object.defineProperty(o, 'y', { value: 1, get() {} })),
  msg(() => Object.defineProperty(o, 'y', { get: 1 })),
  msg(() => Object.defineProperty(1, 'y', {})),
  msg(() => Object.defineProperty(o, 'y', 1)),
  msg(() => { delete o.x }),
  msg(() => Object.defineProperty(Object.preventExtensions({}), 'z', { value: 1 })),
]
const d = Object.getOwnPropertyDescriptor(o, 'g')
const props = Object.defineProperties({}, { a: { value: 1, enumerable: true }, b: { value: 2 } })
const c = Object.create({ inherited: 1 }, { own: { value: 2, enumerable: true } })
return [out, o.x, o.g, hidden, Object.keys(o), typeof d.get, d.enumerable,
  Object.keys(props), props.b, Object.keys(c), c.inherited,
  Object.getOwnPropertyNames(o), JSON.stringify(Object.getOwnPropertyDescriptor(o, 'x'))]
