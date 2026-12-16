const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const j = (x) => JSON.stringify(x)
// URLSearchParams set, delete, get and values with duplicates, lone surrogates and conversions.
const p = new URLSearchParams('a=1&b=2&a=3&c=4&a=5')
p.set('a', 'x'); p.set('new', 9); p.set({ toString() { return 'obj' } }, null)
console.log(p.toString(), j([...p.values()]), j([...p.keys()]), p.get('zz'), p.getAll('zz').length, p.has('b', '2'), p.has('b', '3'), p.size)
p.delete('b', 'nope'); p.delete('b', '2'); p.delete('c', undefined); p.delete('new')
console.log(p.toString(), p.get('\ud800'), new URLSearchParams({ '\ud800': '\udc00' }).toString(), j([...new URLSearchParams([['x', 1], ['y', 2]]).values()]))
console.log(t(() => URLSearchParams()), t(() => new URLSearchParams([[1]])), t(() => new URLSearchParams([5])), t(() => new URLSearchParams(Symbol.asyncIterator)), new URLSearchParams(new URLSearchParams('q=1')).toString(), new URLSearchParams(null).toString(), new URLSearchParams(5).toString(), t(() => new URLSearchParams({ get a() { return 'g' } }).toString()))
const it = { *[Symbol.iterator]() { yield ['k', { toString() { return 'v' } }]; yield new Set(['s', 't']) } }
console.log(new URLSearchParams(it).toString(), t(() => new URLSearchParams({ *[Symbol.iterator]() { yield ['k', { toString() { throw new Error('ts') } }] } })), t(() => URLSearchParams.prototype.set.call({}, 'a', 'b')), t(() => URLSearchParams.prototype.values.call(5)))
// Headers set, delete, values and the console form.
const h = new Headers({ 'X-A': '1', 'x-b': '2' })
h.append('x-a', '3'); h.set('X-A', 'one'); h.set('x-c', ' padded\t'); h.set('Set-Cookie', 'a=1'); h.append('set-cookie', 'b=2')
console.log(j([...h.values()]), j([...h.keys()]), h.get('x-a'), h.has('X-B'), j(h.getSetCookie()))
h.delete('X-B'); h.delete('missing')
console.log(j([...h]), t(() => h.set('bad name', 'v')), t(() => h.set('x', 'a\nb')), t(() => h.delete('bad name')), t(() => Headers.prototype.set.call({}, 'a', 'b')), t(() => Headers()), t(() => new Headers(5)), t(() => new Headers([['a']])), t(() => new Headers([5])))
console.log(new Headers(), new Headers({ a: '1' }), new URLSearchParams('a=1&b=2'), new Headers(new Headers({ z: 'q' })).get('z'))
// URL parse failures, setters with invalid values, and URL.parse with a base.
const u = new URL('https://user:pw@example.com:8080/p/a?q=1#h')
u.port = 'abc'; u.protocol = '1bad'; u.hostname = ''; u.hash = ''; u.search = ''; u.username = 'u s'
console.log(u.href, URL.parse('nope'), URL.parse('/x', 'https://b.example/') + '', URL.parse('x', 'bad base'), URL.canParse('a:b'), t(() => new URL('nope')), t(() => URL()), t(() => URL.prototype.toString.call({})), j(new URL('http://a/?x=1').searchParams.get('x')))
u.searchParams.set('k', 'v'); u.searchParams.delete('k')
console.log(u.search, u.href, u.toJSON(), String(new URL('file:///C:/x')), new URL('blob:https://a/b').origin, t(() => { u.href = 'not a url' }))
// structuredClone of each kind and uncloneable values.
const cyc = { a: [1, 2], b: { c: 1 } }
const cl = structuredClone(cyc)
console.log(cl.b.c, cl.a !== cyc.a, j(structuredClone([1, , 3])), structuredClone(new Date(5)).getTime(), structuredClone(/a/gi).flags, j([...structuredClone(new Map([[1, { x: 1 }]]))]), j([...structuredClone(new Set([1]))]), structuredClone(new Uint16Array([1, 2]))[1], structuredClone(new ArrayBuffer(3)).byteLength, structuredClone(5n) === 5n, structuredClone(new Error('em')).message, structuredClone(new RangeError('re')) instanceof RangeError, structuredClone(Object.assign(new TypeError('x'), { name: 'Custom' })).name, structuredClone(new Error('c', { cause: 1 })).cause)
console.log(t(() => structuredClone(() => 1)), t(() => structuredClone(Symbol.iterator)), t(() => structuredClone({ f() {} })), t(() => structuredClone(new WeakMap())), t(() => structuredClone(Promise.resolve())), t(() => structuredClone(new URL('http://a/'))), t(() => structuredClone(new Headers())), t(() => structuredClone()), t(() => j(structuredClone({ get g() { return 'gv' } }))), j(structuredClone(Object.create({ inherited: 1 }))), t(() => structuredClone(new String('s')) + ''), t(() => structuredClone(Object(1)) + 1), t(() => structuredClone(new Boolean(false)) + ''))
const dup = new Headers([['set-cookie', 'a'], ['Set-Cookie', 'b'], ['x', '1'], ['X', '2']])
console.log(dup, t(() => new Headers(null)), t(() => new Headers('str')), t(() => new URLSearchParams([['a', 'b', 'c']])), new URL('http://a/#').hash, new URL('http://a/#x').hash)
