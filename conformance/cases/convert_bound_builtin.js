// Bound conversion methods and getters met by built-ins that convert their
// arguments themselves: Math, String and Number functions, Date, typed
// arrays, and bound functions as accessors read by Object.assign and JSON.
function main() {
  const out = []
  const t = (name, f) => { try { out.push([name, f()]) } catch (e) { out.push([name, e.name + ': ' + e.message]) } }
  const four = { valueOf: (() => 4).bind(null) }
  const bb = { valueOf: ((a, b) => a * b).bind(null, 2).bind(null, 3) }
  t('Math.max', () => Math.max(four, 1))
  t('Math.max bb', () => Math.max(bb))
  t('String', () => String({ toString: (() => 's').bind(null) }))
  t('Number', () => Number(four))
  t('at', () => 'abcdef'.at(four))
  t('slice', () => [1, 2, 3, 4, 5, 6].slice(four))
  t('padStart', () => 'x'.padStart(four, '-'))
  t('repeat', () => 'ab'.repeat(bb))
  t('Date', () => new Date(Date.UTC(2020, four)).getUTCMonth())
  t('typed', () => new Uint8Array(four).length)
  t('toFixed', () => (1.23456).toFixed(four))
  t('parseInt', () => parseInt({ toString: (() => '42').bind(null) }))
  t('includes', () => 'abc'.includes({ toString: (() => 'b').bind(null) }))
  t('fromCharCode', () => String.fromCharCode({ valueOf: (() => 65).bind(null) }))
  t('assign getter', () => Object.assign({}, Object.defineProperty({}, 'g', { get: (() => 'G').bind(null), enumerable: true })))
  t('JSON getter', () => JSON.stringify(Object.defineProperty({}, 'g', { get: (() => 'J').bind(null), enumerable: true })))
  t('entries getter', () => Object.entries(Object.defineProperty({}, 'g', { get: (() => 'E').bind(null), enumerable: true })))
  t('join toString', () => [{ toString: (() => 'j').bind(null) }, 1].join())
  t('sort toString', () => [{ toString: (() => 'b').bind(null) }, { toString: (() => 'a').bind(null) }].sort().map(String))
  t('Math.max call', () => Math.max({ valueOf: Function.prototype.call.bind(() => 9) }))
  t('String call', () => String({ toString: Function.prototype.call.bind(() => 'c') }))
  return out
}
main()
