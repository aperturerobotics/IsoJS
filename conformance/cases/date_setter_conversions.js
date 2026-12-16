const out = [];
const log = (s) => out.push(s);
const d = new Date(0);
out.push(d.setUTCHours(5, { valueOf() { log('min'); d.setTime(86400000 * 10); return 1; } }));
out.push(d.getTime());
const n = new Date(NaN);
out.push(n.setHours({ valueOf() { log('h'); n.setTime(0); return 1; } }));
out.push(n.setUTCFullYear(1970, { valueOf() { log('m'); return 2; } }));
out.push(new Date({ [Symbol.toPrimitive](h) { log(h); return 7; } }).getTime());
out.push(new Date({ toString() { return '2020-01-01T00:00:00Z'; }, valueOf() { return {}; } }).getTime());
out.push(Date.UTC(2020, { valueOf() { log('utc'); return 1; } }, 3));
out.push(new Date(2020, 0, 1, 0, 0, 0, 0, { valueOf() { log('eighth'); return 1; } }).getMonth());
try { new Date(1, { valueOf() { throw new Error('vt'); } }); } catch (x) { log(x.message); }
try { d.setMonth(Symbol()); } catch (x) { log(x.constructor.name); }
out
