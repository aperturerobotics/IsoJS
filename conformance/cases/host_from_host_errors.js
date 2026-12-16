// host: fixture
// Errors crossing into the program as values: the class each name gives, the
// message, a hidden cause, and the fields from_host defines and the ones it
// skips.
const out = []
const show = (e) => [e instanceof Error, Object.getPrototypeOf(e).constructor.name, e.name, e.message,
  Object.keys(e), Object.getOwnPropertyNames(e).sort(), 'cause' in e, Object.getOwnPropertyDescriptor(e, 'cause')?.enumerable ?? null]
const e = host.value('error')
out.push(show(e))
out.push([e instanceof TypeError, e.code, e.constructor === TypeError, e.detail.a instanceof Date, e.when.getTime(), typeof e.fn])
out.push(show(e.cause), e.cause instanceof RangeError, e.cause.depth)
out.push(e.stack.split('\n')[0])
const c = host.value('custom-error')
out.push(show(c), c.code)
out.push(show(host.value('uri-error')), host.value('uri-error') instanceof URIError)
out.push(show(host.value('aggregate-error')), host.value('aggregate-error') instanceof AggregateError)
const bc = host.value('bad-cause')
out.push(show(bc), bc.ok, 'bad' in bc)
const l = host.value('located')
out.push(show(l), l instanceof RangeError)
const fl = host.value('failure')
out.push(show(fl), String(fl))
return out
