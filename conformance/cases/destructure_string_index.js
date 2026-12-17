// Object destructuring reads a string primitive's index keys by name: code
// units below its length, undefined past it.
const { 0: a } = 'abc'; console.log(a);
const { 0: b, ...r1 } = 'abc'; console.log(b, JSON.stringify(r1));
const { 1: c, length } = 'abc'; console.log(c, length);
const { 0: d, ...r2 } = ['x', 'y']; console.log(d, JSON.stringify(r2));
const s = 'abc'; console.log(s[0], s['0']);
const { '0': e, ...r3 } = 'abc'; console.log(e);
const { 7: past, length: L } = 'abc'; console.log(String(past), L);
const { 0: hi, 1: lo } = '\u{1F600}'; console.log(hi.charCodeAt(0), lo.charCodeAt(0));
function pick({ 2: third }) { return third; }
console.log(pick('xyz'), pick('xy') === undefined);
