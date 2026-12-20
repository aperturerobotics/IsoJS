// ToPropertyDescriptor reads each field through the prototype chain, in the
// specification's order, running getters and seeing fields of any object.
const log = []
const spy = {}
for (const f of ['enumerable', 'configurable', 'value', 'writable']) {
  Object.defineProperty(spy, f, { get() { log.push(f); return f !== 'writable' }, enumerable: true })
}
const a = {}
Object.defineProperty(a, 'x', spy)
console.log(log.join(','), JSON.stringify(Object.getOwnPropertyDescriptor(a, 'x')))

const inherited = Object.create({ value: 7, enumerable: true })
const b = {}
Object.defineProperty(b, 'y', Object.create(inherited))
console.log(b.y, Object.keys(b).join(','))

const bare = Object.create(null)
bare.value = 3
const c = {}
Object.defineProperty(c, 'z', bare)
console.log(c.z, JSON.stringify(Object.getOwnPropertyDescriptor(c, 'z')))

const arr = [1]
arr.value = 'from array'
arr.writable = true
const d = {}
Object.defineProperty(d, 'w', arr)
console.log(d.w, Object.getOwnPropertyDescriptor(d, 'w').writable)

function fn() {}
fn.get = function () { return 'via fn' }
const e = {}
Object.defineProperty(e, 'v', fn)
console.log(e.v)

Object.prototype.enumerable = true
const f = {}
Object.defineProperty(f, 'u', { value: 1 })
delete Object.prototype.enumerable
console.log(Object.keys(f).join(','))

Object.prototype.get = 5
try {
  Object.defineProperty({}, 't', {})
} catch (err) {
  console.log(err.constructor.name)
}
delete Object.prototype.get

try {
  Object.defineProperty({}, 's', { get() {}, value: 1 })
} catch (err) {
  console.log(err.constructor.name)
}
