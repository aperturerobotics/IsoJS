// known-broken: Date toLocaleDateString ignores the en-GB pattern
const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// toLocaleString on numbers, dates, arrays and bigints with locales.
const d = new Date(Date.UTC(2021, 2, 4, 15, 6, 7))
console.log((1234567.891).toLocaleString(), (1234567.891).toLocaleString('de-DE'), 12345678901234567890n.toLocaleString('en-IN'))
console.log(d.toLocaleString('en-US', { timeZone: 'UTC' }), d.toLocaleDateString('en-GB', { timeZone: 'UTC' }), d.toLocaleTimeString('en-US', { timeZone: 'UTC', hour12: false }))
console.log([1234, d].toLocaleString('en-US', { timeZone: 'UTC' }), [1234.5, null, undefined, 7n].toLocaleString('de-DE'), t(() => (1).toLocaleString('xx-invalid-!!')))
