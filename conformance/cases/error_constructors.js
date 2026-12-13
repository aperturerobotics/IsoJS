const names = ['Error', 'TypeError', 'RangeError', 'SyntaxError', 'ReferenceError', 'EvalError', 'URIError', 'AggregateError']
const ctors = [Error, TypeError, RangeError, SyntaxError, ReferenceError, EvalError, URIError, AggregateError]
const links = ctors.map((C, i) => [
  C.name === names[i],
  C.length,
  C.prototype.constructor === C,
  i === 0 || Object.getPrototypeOf(C) === Error,
  i === 0 || Object.getPrototypeOf(C.prototype) === Error.prototype,
  C.prototype.name,
  C.prototype.message,
  Object.keys(C.prototype).length,
])
const e = new TypeError('bad')
const called = RangeError('no new')
const bare = new Error()
const inherited = new Error('x', Object.create({ cause: 'up' }))
const toStr = Error.prototype.toString
let threw = ''
try { toStr.call(1) } catch (err) { threw = err.constructor.name + ': ' + err.message }
const agg = AggregateError(new Set([1, 2]), 'many', { cause: 3 })
return {
  links,
  instance: [e.constructor.name, e instanceof TypeError, e instanceof Error, e.message, String(e), Object.keys(e)],
  called: [called instanceof RangeError, called.message],
  bare: [bare.hasOwnProperty('message'), bare.message, String(bare), bare.hasOwnProperty('cause')],
  cause: [inherited.cause, inherited.hasOwnProperty('cause')],
  isError: [Error.isError(e), Error.isError({ name: 'Error', message: '' }), Error.isError(Object.create(Error.prototype)), Error.isError()],
  toString: [
    toStr.call({}),
    toStr.call({ name: '', message: 'only' }),
    toStr.call({ name: 'N', message: '' }),
    toStr.call({ name: undefined, message: 5 }),
    threw,
  ],
  agg: [agg.errors, agg.message, agg.cause, agg.constructor === AggregateError],
  stack: typeof e.stack,
}
