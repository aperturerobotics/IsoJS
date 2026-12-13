// known-broken: Date toLocaleString narrow widths, zone names, calendars and locales
const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Date.prototype.toLocaleString, toLocaleDateString and toLocaleTimeString
// with styles, fields, hour cycles, calendars and time zone names.
const d = new Date(Date.UTC(2021, 2, 4, 15, 6, 7, 89))
const f = (o, k) => t(() => d[k || 'toLocaleString']('en-US', Object.assign({ timeZone: 'UTC' }, o)))
console.log(f({ dateStyle: 'full' }), f({ dateStyle: 'long', timeStyle: 'medium' }), f({ timeStyle: 'short' }), f({ dateStyle: 'short' }))
console.log(f({ weekday: 'long' }), f({ weekday: 'narrow', month: 'narrow' }), f({ era: 'short', year: 'numeric' }), f({ month: 'long', day: 'numeric' }))
console.log(f({ hour: 'numeric', hourCycle: 'h23' }), f({ hour: 'numeric', hourCycle: 'h24' }), f({ hour: 'numeric', hour12: false }), f({ hour: 'numeric', dayPeriod: 'short' }), f({ second: 'numeric', fractionalSecondDigits: 2 }))
console.log(['short', 'long', 'shortOffset', 'longOffset', 'shortGeneric', 'longGeneric'].map((z) => f({ hour: 'numeric', timeZoneName: z })).join(' | '))
console.log(f({ timeZone: 'America/New_York', hour: 'numeric', minute: '2-digit' }), f({ timeZone: 'Asia/Kolkata', timeStyle: 'long' }), f({ timeZone: 'Nope/Zone' }), f({ timeZone: '+05:30', timeStyle: 'long' }))
console.log(f({ calendar: 'buddhist', year: 'numeric' }), f({ calendar: 'japanese', era: 'long', year: 'numeric' }), f({ calendar: 'hebrew', dateStyle: 'medium' }), f({ calendar: 'islamic', dateStyle: 'medium' }), f({ calendar: 'chinese', dateStyle: 'medium' }), f({ calendar: 'persian', dateStyle: 'medium' }))
console.log(f({ formatMatcher: 'basic', month: 'short' }), f({ localeMatcher: 'lookup', month: 'short' }), f({ dateStyle: 'full', weekday: 'long' }), f({ hour: 'numeric' }, 'toLocaleDateString'), f({ month: 'long' }, 'toLocaleTimeString'))
console.log(t(() => d.toLocaleString('de-DE', { timeZone: 'UTC' })), t(() => d.toLocaleDateString('en-GB', { timeZone: 'UTC' })), t(() => d.toLocaleTimeString('ja-JP', { timeZone: 'UTC' })), t(() => d.toLocaleString('en-u-ca-buddhist-hc-h23', { timeZone: 'UTC' })))
console.log(t(() => new Date(NaN).toLocaleString()), typeof d.toLocaleString(), f({ dateStyle: 'x' }), f({ fractionalSecondDigits: 4 }))
