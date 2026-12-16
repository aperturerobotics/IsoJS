// host: fixture
// Values round trip through host.echo: what the program gets back for each
// kind it sends.
const out = []
const [a, b, c, d, e, f] = host.echo([1, , 3], new Map([[1, 'a']]), new Set(['x']), new Date(0), /x/g, new URL('https://a.b/'))
out.push([a.length, 1 in a, b.get(1), [...c], d.getTime(), e.flags, f.href])
const [g, h, i, j] = host.echo(new Uint8Array([1, 2]), Buffer.from('ab'), new Float64Array([0.5]), new ArrayBuffer(2))
out.push([g.constructor.name, Buffer.isBuffer(h), h.toString(), i.constructor.name, [...i], j.constructor.name])
const [err] = host.echo(Object.assign(new TypeError('t', { cause: 1 }), { code: 'C' }))
out.push([err.name, err.message, err.cause, err.code, Object.keys(err)])
const [o] = host.echo({ z: 1, a: { b: [null, undefined] } })
out.push(JSON.stringify(o), Object.keys(o))
const sent = { n: 1 }
const [back] = host.echo(sent)
out.push(back === sent, host.echo().length, host.echo(undefined).length)
const [p] = host.echo(new URLSearchParams('a=1'))
out.push([p.constructor.name, p.toString()])
return out
