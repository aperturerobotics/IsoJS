const t = (f) => { try { return f() } catch (e) { return [e.name, e.message] } }
// Each entry of psychoscript's constant name tables that line coverage can't
// credit one by one: the option names toLocaleString and localeCompare read,
// in order; Date's getters; DataView's getters and setters; the number styles
// and rounding modes; the regexp string properties; the global names; and
// the Promise combinators' names in their errors.
const out = []
const optionNames = ['localeMatcher', 'calendar', 'numberingSystem', 'hour12', 'hourCycle', 'timeZone', 'weekday', 'era', 'year',
  'month', 'day', 'dayPeriod', 'hour', 'minute', 'second', 'fractionalSecondDigits', 'timeZoneName', 'formatMatcher', 'dateStyle',
  'timeStyle', 'usage', 'collation', 'numeric', 'caseFirst', 'sensitivity', 'ignorePunctuation', 'style', 'currency',
  'currencyDisplay', 'currencySign', 'unit', 'unitDisplay', 'notation', 'minimumIntegerDigits', 'minimumFractionDigits',
  'maximumFractionDigits', 'minimumSignificantDigits', 'maximumSignificantDigits', 'roundingIncrement', 'roundingMode',
  'roundingPriority', 'trailingZeroDisplay', 'compactDisplay', 'useGrouping', 'signDisplay', 'bogus']
const spy = (log) => {
  const o = {}
  for (const n of optionNames) Object.defineProperty(o, n, { get() { log.push(n); return undefined }, enumerable: true })
  return o
}
const reads = (f) => { const log = []; const r = t(() => f(spy(log))); return [typeof r === 'string' ? 'ok' : r, log] }
const d = new Date(Date.UTC(2020, 5, 15, 12, 30, 45, 678))
out.push(reads((o) => d.toLocaleString('en', o)), reads((o) => d.toLocaleDateString('en', o)), reads((o) => d.toLocaleTimeString('en', o)))
out.push(reads((o) => 'a'.localeCompare('b', 'en', o) + ''), reads((o) => (1234.5).toLocaleString('en', o)), reads((o) => (12n).toLocaleString('en', o)))

const getters = ['getFullYear', 'getMonth', 'getDate', 'getDay', 'getHours', 'getMinutes', 'getSeconds', 'getMilliseconds',
  'getUTCFullYear', 'getUTCMonth', 'getUTCDate', 'getUTCDay', 'getUTCHours', 'getUTCMinutes', 'getUTCSeconds', 'getUTCMilliseconds']
out.push(getters.map((g) => [g, d[g].name, d[g].length, typeof d[g](), new Date(NaN)[g](), g.includes('UTC') ? d[g]() : null,
  t(() => Date.prototype[g].call({}))]))

const types = [['Int8', -5], ['Uint8', 250], ['Int16', -1234], ['Uint16', 65000], ['Int32', -123456789], ['Uint32', 4000000000],
  ['Float16', 1.5], ['Float32', 3.25], ['Float64', Math.PI], ['BigInt64', -(2n ** 40n)], ['BigUint64', 2n ** 63n]]
out.push(types.map(([ty, v]) => {
  const dv = new DataView(new ArrayBuffer(16))
  return [ty, t(() => { dv['set' + ty](1, v); return [dv['get' + ty](1), dv['get' + ty](1, true), [...new Uint8Array(dv.buffer)].join(',')] }),
    t(() => { dv['set' + ty](1, v, true); return [dv['get' + ty](1, true), [...new Uint8Array(dv.buffer)].join(',')] }),
    t(() => dv['get' + ty](15 + 1)), t(() => dv['set' + ty](-1, v)), dv['get' + ty].name, dv['set' + ty].length]
}))

const styles = [['decimal', {}], ['percent', {}], ['currency', { currency: 'EUR' }], ['unit', { unit: 'meter' }], ['bogus', {}]]
out.push(styles.map(([s, extra]) => [s, t(() => (0.256).toLocaleString('en', { style: s, ...extra }))]))
const modes = ['ceil', 'floor', 'expand', 'trunc', 'halfCeil', 'halfFloor', 'halfExpand', 'halfTrunc', 'halfEven', 'bogus']
out.push(modes.map((m) => [m, [1.25, 1.35, -1.25, -1.35, 1.2, -1.2].map((x) => t(() => x.toLocaleString('en', { roundingMode: m, maximumFractionDigits: 1 })))]))

const props = ['Basic_Emoji', 'Emoji_Keycap_Sequence', 'RGI_Emoji_Modifier_Sequence', 'RGI_Emoji_Flag_Sequence', 'RGI_Emoji_Tag_Sequence',
  'RGI_Emoji_ZWJ_Sequence', 'RGI_Emoji', 'Bogus_Emoji']
const samples = ['😀', '#️⃣', '👍🏽', '🇺🇸', '🏴󠁧󠁢󠁳󠁣󠁴󠁿', '👨‍👩‍👧', 'a']
out.push(props.map((p) => [p, t(() => samples.map((s) => new RegExp('^\\p{' + p + '}$', 'v').test(s))), t(() => new RegExp('\\p{' + p + '}', 'u').source)]))

out.push([t(() => typeof require), typeof undefined, typeof NaN, typeof Infinity, typeof Object, typeof Function, typeof Array, typeof Math,
  typeof JSON, typeof console, typeof Promise, typeof Symbol, typeof Iterator, typeof Number, typeof BigInt, typeof String, typeof Boolean,
  typeof parseInt, typeof parseFloat, typeof isFinite, typeof isNaN, typeof Date, typeof RegExp, typeof Map, typeof Set, typeof WeakMap,
  typeof WeakSet, typeof URL, typeof URLSearchParams, t(() => typeof Headers), typeof ArrayBuffer, typeof DataView, typeof Uint8Array,
  typeof Buffer, typeof Uint16Array, typeof Uint32Array, typeof Int32Array, typeof Float32Array, typeof Float64Array, typeof Int8Array,
  typeof Uint8ClampedArray, typeof Int16Array, typeof Float16Array, typeof BigInt64Array, typeof BigUint64Array, typeof TextEncoder,
  typeof TextDecoder, typeof encodeURI, typeof encodeURIComponent, typeof decodeURI, typeof decodeURIComponent, typeof atob, typeof btoa,
  typeof crypto, typeof structuredClone])

for (const c of ['all', 'allSettled', 'any', 'race']) {
  out.push([c, Promise[c].name, Promise[c].length, await Promise[c](5).then((v) => ['ok', v], (e) => [e.name, e.message]),
    await Promise[c]({ length: 1, 0: 1 }).then((v) => ['ok', v], (e) => [e.name, e.message])])
}
// A run's result can't hold a BigInt, so BigInts print as text.
const plain = (v) => typeof v === 'bigint' ? v + 'n' : Array.isArray(v) ? v.map(plain) : v
return plain(out)
