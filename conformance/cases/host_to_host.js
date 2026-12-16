// host: fixture
// Values crossing to a host function as host.show renders them: each kind
// psychoscript's to_host gives, holes, Map and Set entries, error causes and
// fields, and the leaves (Date, RegExp, URL, URLSearchParams, bytes, Buffer
// and typed arrays).
const out = []
out.push(host.show(undefined, null, true, 0, -0, 1.5, NaN, -Infinity, 1e21, 'a"b\\c\n', '\ud800x'))
out.push(host.show([1, , 3], [], [undefined]))
const sparse = []
sparse[3] = 'x'
out.push(host.show(sparse))
out.push(host.show({ a: 1, b: { c: [2] }, d: undefined }, Object.create(null)))
out.push(host.show(new Map([['k', 1], [{}, [2]]]), new Set([1, 'x', null])))
out.push(host.show(new Date(1500000000000), new Date(NaN), /a+(b)/gi, new RegExp('x/y', 'y')))
out.push(host.show(new URL('https://example.com/p?q=1#h'), new URLSearchParams('a=1&b=x%20y&a=2')))
out.push(host.show(new Uint8Array([1, 2, 255]), Buffer.from('hi'), new Float32Array([1.5, -2]), new Int16Array([-1, 2])))
out.push(host.show(new ArrayBuffer(3), new DataView(new ArrayBuffer(2)), new Uint8Array(new ArrayBuffer(8), 2, 3)))
out.push(host.show(new TypeError('bad'), new RangeError('r', { cause: 'why' })))
const e = new Error('m', { cause: new Error('inner') })
e.code = 'E1'
e.extra = { a: [1] }
out.push(host.show(e))
class MyError extends Error {
  constructor(m) {
    super(m)
    this.name = 'MyError'
    this.n = 2
  }
}
out.push(host.show(new MyError('mine')))
const left = new Error('left')
left.fn = () => 1
left.sym = Symbol.iterator
left.ok = 1
left.cause = Symbol.asyncIterator
out.push(host.show(left))
const acc = {}
Object.defineProperty(acc, 'set', { set(v) {}, enumerable: true })
acc.x = 1
out.push(host.show(acc))
const order = []
const g = { get a() { order.push('a'); return 1 }, b: 2, get c() { order.push('c'); return [3] } }
out.push(host.show(g), order)
out.push(host.show({ ['__proto__']: 1, ok: 2 }))
out.push(host.show({ 2: 'two', b: 'b', 1: 'one', a: 'a' }))
return out
