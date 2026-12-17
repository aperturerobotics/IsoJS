const d = Object.getOwnPropertyDescriptor(Symbol.prototype, 'description')
const o = Object.create(Symbol.prototype)
Object.defineProperty(o, 'description', d)
try { console.log(o.description) } catch (e) { console.log(e.message) }
const p = Object.create(o)
try { console.log(p.description) } catch (e) { console.log(e.message) }
