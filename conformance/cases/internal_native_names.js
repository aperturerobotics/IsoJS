const t = (f) => { try { return f() } catch (e) { return [e.name, e.message] } }
// Names psychoscript gives its internal natives, and where they could leak
// into JS: the arguments iterator's name and source text, the promise
// resolving functions' names, stacks through iterator helper callbacks and
// Array.fromAsync, and each internal name as an unbound identifier.
const out = []
const st = (e) => String(e.stack).split('\n').slice(0, 4)
out.push(t(() => (function () { const f = arguments[Symbol.iterator]; return [f.name, String(f), f.length, f === Array.prototype.values] })(1)))
let res, rej
new Promise((a, b) => { res = a; rej = b })
out.push([res.name, rej.name, String(res), String(rej), res.length, rej.length])
out.push(t(() => Promise.withResolvers && [Promise.withResolvers().resolve.name, Promise.withResolvers().reject.name]))
out.push(t(() => { try { [1].values().map(() => { throw new Error('m') }).toArray() } catch (e) { return st(e) } }))
out.push(t(() => { try { [1].values().filter(() => { throw new Error('f') }).next() } catch (e) { return st(e) } }))
out.push(t(() => { try { [1].values().flatMap(() => 5).next() } catch (e) { return [e.message, st(e)] } }))
out.push(t(() => { try { Iterator.from({ next: 1 }).next() } catch (e) { return [e.message, st(e)] } }))
out.push(await Array.fromAsync([1], () => { throw new Error('a') }).then(() => 'ok', (e) => st(e)))
out.push(await Array.fromAsync([Promise.reject(new Error('r'))]).then(() => 'ok', (e) => st(e)))
out.push(String(Array.fromAsync), Array.fromAsync.name, Array.fromAsync.length)
out.push(['argumentsValues', t(() => typeof argumentsValues)])
out.push(['helper_callback', t(() => typeof helper_callback)])
out.push(['helper_throw', t(() => typeof helper_throw)])
out.push(['require_native', t(() => typeof require_native)])
out.push(['import_native', t(() => typeof import_native)])
out.push(['host_native', t(() => typeof host_native)])
out.push(['promise_like_method', t(() => typeof promise_like_method)])
out.push(['park', t(() => typeof park)])
out.push(['reader_closed', t(() => typeof reader_closed)])
out.push(['resolver_resolve', t(() => typeof resolver_resolve)])
out.push(['resolver_reject', t(() => typeof resolver_reject)])
out.push(t(() => typeof $Callback), t(() => typeof $Throw))
out.push(t(() => Object.groupBy([1, 2, 3], (x) => (x % 2 ? 'odd' : 'even'))), t(() => [...Map.groupBy([1, 2], (x) => x > 1)]))
out.push(t(() => typeof Response), t(() => typeof ReadableStream), t(() => typeof fetch))
const code = (f) => { try { f(); return null } catch (e) { return e.code } }
out.push([
  code(() => Buffer.from('x', 'bogus')) === 'ERR_UNKNOWN_ENCODING',
  code(() => Buffer.from(123)) === 'ERR_INVALID_ARG_TYPE',
  code(() => Buffer.alloc(2).readUInt8(5)) === 'ERR_OUT_OF_RANGE',
  code(() => Buffer.alloc(3).swap32()) === 'ERR_INVALID_BUFFER_SIZE',
  code(() => Buffer.alloc(2).readUInt32LE(0)) === 'ERR_BUFFER_OUT_OF_BOUNDS',
])
out.push([
  Object.prototype.toString.call(null) === '[object Null]',
  Object.prototype.toString.call(undefined) === '[object Undefined]',
  (function () { return Object.prototype.toString.call(arguments) })() === '[object Arguments]',
  t(() => Object.prototype.toString.call(crypto) === '[object Crypto]'),
])
out.push(t(() => typeof Array$fromAsync))
// A Response exists only when a host function returns one, and the runner has
// no host, so none of its members is reachable.
for (const m of ['arrayBuffer', 'bodyUsed', 'cancel', 'formData', 'mode', 'pipeThrough', 'pipeTo', 'redirected', 'releaseLock', 'statusText', 'tee']) {
  out.push([m, t(() => Response.prototype[m]), t(() => new Response('x')[m])])
}
out.push(await (async () => (await fetch('https://example.invalid')).statusText)().then((v) => v, (e) => [e.name, e.message]))
return out
