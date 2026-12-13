const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } };
const d = new Date(Date.UTC(2021, 11, 31, 23, 59, 58, 7));
const bad = new Date(NaN);
const g = ['getUTCFullYear','getUTCMonth','getUTCDate','getUTCDay','getUTCHours','getUTCMinutes','getUTCSeconds','getUTCMilliseconds','getTime','valueOf'];
const f = ['toISOString','toJSON','toString','toUTCString','toGMTString'];
const l = ['toLocaleString','toLocaleDateString','toLocaleTimeString'];
const utc = { timeZone: 'UTC' };
return [
  g.map(n => d[n]()), g.map(n => bad[n]()), f.map(n => t(() => d[n]())), f.map(n => t(() => bad[n]())), l.map(n => t(() => d[n]('en-US', utc))), l.map(n => t(() => bad[n]('en-US', utc))),
  t(() => d.toLocaleString(null)), t(() => d.toLocaleString('en-US', null)), t(() => d.toLocaleString('en-US', { timeZone: 'Nowhere/City' })), t(() => d.toLocaleTimeString('en-US', { dateStyle: 'short', timeZone: 'UTC' })),
  t(() => Date.prototype.getTime.call({})), t(() => Date.prototype.toISOString.call(1)), t(() => Date.prototype.getUTCDay.call([])),
  t(() => new Date('2020-01-02')), t(() => new Date('2020-01-02T03:04:05Z').getTime()), t(() => new Date('nope').getTime()),
  t(() => Date.parse('Thu, 01 Jan 1970 00:00:00 GMT')), t(() => Date.parse('2000-02-30')), t(() => Date.UTC()), t(() => Date.UTC(99)), t(() => Date.UTC(2020, 13, 40)),
  t(() => typeof Date()), t(() => typeof Date.now()), t(() => new Date(d).getTime() === d.getTime()), t(() => new Date(8.64e15 + 1).getTime()), t(() => new Date(-1).toISOString()),
  t(() => new Date(Date.UTC(-5, 0)).toISOString()), t(() => new Date(Date.UTC(12345, 0)).toISOString()),
  t(() => { const e = new Date(0); return [e.setUTCFullYear(2001, 5), e.setUTCHours(25), e.setUTCMinutes(61, 61, 1001), e.setUTCDate(0), e.setTime('5'), e.setUTCSeconds(), e.getTime()] }),
  t(() => { const e = new Date(NaN); return [e.setUTCHours(1), e.setUTCFullYear(2000), e.toISOString()] }),
  t(() => Object.prototype.toString.call(d)), t(() => JSON.stringify({ d, bad })), t(() => d + 1), t(() => d - 1), t(() => `${bad}`), t(() => d < new Date()), t(() => +bad),
  t(() => Date.length), t(() => Date.UTC.length), t(() => Date.prototype.setHours.length), t(() => Date.prototype.toJSON.length), t(() => new Date(d.valueOf()).getUTCMilliseconds()),
  t(() => new Date({ valueOf() { return 5 } }).getTime()), t(() => new Date({ toString() { return '1970-01-01T00:00:00.010Z' }, valueOf: undefined }).getTime()), t(() => new Date(true).getTime()), t(() => new Date(null).getTime()), t(() => new Date(undefined).getTime()),
  t(() => new Date(2020, 1, 1, 1, 1, 1, 1, 99).getMilliseconds()), t(() => d.constructor === Date), t(() => Object.keys(d).length), t(() => typeof d), t(() => d instanceof Date), t(() => Date.prototype.constructor === Date),
  t(() => new Date(1e81).getTime()), t(() => new Date(0).setUTCMonth(Symbol.iterator)), t(() => new Date(0).setUTCMonth({ valueOf() { throw new RangeError('vo') } })),
  t(() => [new Date(0)].join()), t(() => String(new Date(0))), t(() => new Date(0).toLocaleString('en-US', { timeZone: 'UTC' })),
  d, bad, [d], { d }
];
