// A log line longer than the longest string fails as a string would.
const s = 'x'.repeat(1 << 24)
try { console.log(s, s); console.log('logged') } catch (e) { console.log('err', e.name, e.message) }
console.log('after', s.length)
