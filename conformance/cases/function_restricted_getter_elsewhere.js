// Function.prototype's caller and arguments halves throw their restricted
// error under any key and receiver, including a built-in's read of them.
const t = (n, f) => { try { console.log(n, f()) } catch (e) { console.log(n + '!' + e.name + ':' + e.message) } }
const size = Object.getOwnPropertyDescriptor(Map.prototype, 'size')
const cal = Object.getOwnPropertyDescriptor(Function.prototype, 'caller')
const desc = Object.getOwnPropertyDescriptor(Symbol.prototype, 'description')
const define = get => { const d = {}; Object.defineProperty(d, 'x', {get, enumerable: true}); return Object.keys(Object.defineProperties({}, d)) }
t('dp-size', () => define(size.get))
t('dp-caller', () => define(cal.get))
t('dp-set', () => define(cal.set))
t('dp-desc', () => define(desc.get))
const r = {}
Object.defineProperty(r, 'x', {get: cal.get, enumerable: true})
t('read', () => r.x)
t('tmpl', () => `${r.x}`)
const w = {}
Object.defineProperty(w, 'y', {set: cal.set, get: cal.get})
t('write', () => { w.y = 1; return 'ok' })
t('read-arg', () => { const a = {}; Object.defineProperty(a, 'arguments', {get: cal.get}); return a.arguments })
t('call', () => cal.get.call({}))
t('fn-caller', () => (function () {}).caller)
t('proto-caller', () => Object.create(Function.prototype).caller)
