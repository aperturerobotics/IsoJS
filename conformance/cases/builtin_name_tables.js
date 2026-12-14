const t = (f) => { try { return f() } catch (e) { return [e.name, e.code ?? null, e.message] } }
// Every entry of psychoscript's fixed name tables that no other case spells
// out: Date.parse month, weekday and zone words, toUTCString names, calendar
// and collation ids, Buffer error codes and range argument names, regexp
// source escapes and flag order, toString tags, UTF-8 labels and rounding
// priorities.
const out = []
const months = ['january', 'february', 'march', 'april', 'may', 'june', 'july', 'august', 'september', 'october', 'november', 'december',
  'Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec', 'janu', 'ja', 'febr', 'septem']
out.push(months.map((m) => [m, Date.parse(m + ' 2 2020 GMT')]))
const days = ['sunday', 'monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday',
  'Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'satur', 'sa', 'funday']
out.push(days.map((d) => [d, Date.parse(d + ', Jan 2 2020 12:00 GMT')]))
const zones = ['gmt', 'utc', 'ut', 'z', 'est', 'edt', 'cst', 'cdt', 'mst', 'mdt', 'pst', 'pdt', 'GMT', 'UTC', 'UT', 'Z',
  'EST', 'EDT', 'CST', 'CDT', 'MST', 'MDT', 'PST', 'PDT', 'bst', 'cet']
out.push(zones.map((z) => [z, Date.parse('Jan 2 2020 12:00 ' + z)]))
out.push([0, 1, 2, 3, 4, 5, 6].map((i) => new Date(Date.UTC(2020, 0, 5 + i)).toUTCString()))
out.push(Array.from({ length: 12 }, (_, i) => new Date(Date.UTC(2020, i, 1)).toUTCString()))
const cals = ['buddhist', 'chinese', 'coptic', 'dangi', 'ethioaa', 'ethiopic-amete-alem', 'ethiopic', 'gregory', 'gregorian', 'hebrew',
  'indian', 'islamic', 'islamic-umalqura', 'islamic-tbla', 'islamic-civil', 'islamicc', 'islamic-rgsa', 'iso8601', 'japanese', 'persian', 'roc', 'bogus']
const d = new Date(Date.UTC(2020, 5, 15))
out.push(cals.map((c) => [c, t(() => d.toLocaleDateString('en', { calendar: c, timeZone: 'UTC' })), t(() => d.toLocaleDateString('en-u-ca-' + c, { timeZone: 'UTC' }))]))
out.push(['eor', 'phonebk', 'standard', 'search'].map((c) => [c, ['b', 'a', 'ä', 'A'].sort((x, y) => x.localeCompare(y, 'de-u-co-' + c)).join('')]))
out.push([
  t(() => Buffer.from('x', 'bogus')),
  t(() => Buffer.from(123)),
  t(() => Buffer.alloc(2).readUInt8(5)),
  t(() => Buffer.alloc(2).writeUInt8(300, 0)),
  t(() => Buffer.alloc(-1)),
  t(() => Buffer.alloc(3).swap32()),
  t(() => Buffer.alloc(2).readUInt32LE(0)),
  t(() => Buffer.alloc(8).writeDoubleLE(1, 4)),
])
const ab = () => Buffer.from('ab')
out.push({
  targetStart: t(() => ab().compare(ab(), -1)),
  targetEnd: t(() => ab().compare(ab(), 0, 9)),
  sourceStart: t(() => ab().compare(ab(), 0, 2, -1)),
  sourceEnd: t(() => ab().compare(ab(), 0, 2, 0, 9)),
  ok: t(() => Buffer.from('abc').compare(Buffer.from('xbc'), 1, 3, 1, 3)),
})
out.push([new RegExp('\\\u2028').source, new RegExp('\\\u2029').source, new RegExp('a\\\u2028b', 'g').toString(),
  new RegExp('\u2028').source, new RegExp('\\\n').source, new RegExp('\\\r').source])
out.push([new RegExp('', 'ysmigd').flags, new RegExp('', 'vgd').flags, new RegExp('', 'uy').flags, 'dgimsuvy'.split('').map((f) => t(() => new RegExp('', f).flags))])
out.push([undefined, null].map((v) => Object.prototype.toString.call(v)))
out.push((function () { return Object.prototype.toString.call(arguments) })(1))
out.push([typeof crypto, typeof crypto === 'object' ? Object.prototype.toString.call(crypto) : null])
out.push(['unicode-1-1-utf-8', 'unicode11utf8', 'unicode20utf8', 'utf-8', 'utf8', 'x-unicode20utf8', ' UTF8 '].map((l) => t(() => new TextDecoder(l).encoding)))
out.push(['auto', 'morePrecision', 'lessPrecision', 'bogus'].map((p) => t(() => (1.23456).toLocaleString('en', { roundingPriority: p, maximumSignificantDigits: 2, maximumFractionDigits: 3 }))))
out.push([t(() => typeof Bun), t(() => typeof Response), t(() => typeof ReadableStream)])
return out

