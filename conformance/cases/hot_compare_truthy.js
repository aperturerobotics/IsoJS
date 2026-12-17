// Inside the hot loop a relational of two flat strings compares their text
// in UTF-16 order, and the truth of an object or a string is decided there;
// a rope, a mixed pair or an object operand takes the full comparison.
function rel(xs, ys) {
  const out = new Array(xs.length).fill(0);
  for (let i = 0; i < xs.length; i++) {
    const a = xs[i], b = ys[i];
    let m = 0;
    if (a < b) m = m + 1;
    if (a <= b) m = m + 2;
    if (a > b) m = m + 4;
    if (a >= b) m = m + 8;
    const lt = a < b, le = a <= b, gt = a > b, ge = a >= b, ne = a !== b;
    if (lt) m = m + 16;
    if (le) m = m + 32;
    if (gt) m = m + 64;
    if (ge) m = m + 128;
    if (ne) m = m + 256;
    out[i] = m;
  }
  return out.join(' ');
}
let rope = 'ab';
for (let i = 0; i < 6; i++) rope = rope + 'cdefgh';
const big = 'x'.repeat(40);
const xs = ['a', 'b', '', 'a', 'abc', 'ab', '￿', '\u{10000}', 'é', 'Z', rope, rope, big, '10', '10', 1, 'a', null, undefined, NaN, '2', true];
const ys = ['b', 'a', '', '', 'abd', 'abc', '\u{10000}', '￿', 'e', 'a', rope + '', 'abcdefgh', big + 'y', '9', 9, '1', 1, 0, 'x', 'NaN', 10, 'true'];
console.log(rel(xs, ys));
const box = { valueOf() { return 'm'; }, toString() { return 'm'; } };
console.log(rel([box, 'm', box], ['n', box, box]));

function upper(s) {
  let n = 0;
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (c >= 'A' && c <= 'Z') n++;
  }
  return n;
}
console.log(upper('Hello World, ÉCOLE Ünïcode \u{1F600} QZ'), upper(rope + 'ABC'));

function truth(xs) {
  let t = 0, f = 0, s = '';
  for (let i = 0; i < xs.length; i++) {
    const x = xs[i];
    if (x) t++; else f++;
    s += x ? 'T' : 'F';
    if (!x) s += '!';
    s += (x || 'o').length === undefined ? 'n' : 'y';
  }
  return t + '/' + f + ' ' + s;
}
const empty1 = 'abc'.slice(3), empty2 = '' + '', sp = ' ';
console.log(truth([{}, [], '', 'a', empty1, empty2, sp, rope, 0, -0, NaN, 1, null, undefined, true, false, () => 0, new Map(), 0n, 1n, big.slice(40), big]));

let head = null;
for (let i = 0; i < 50; i++) head = { v: i, next: head };
let sum = 0;
for (let p = head; p; p = p.next) sum += p.v;
let walk = 0;
let q = head;
while (q.next) { q = q.next; walk++; }
console.log(sum, walk);

const names = [];
for (let i = 0; i < 30; i++) names.push(i % 3 ? 'n' + i : (i % 2 ? '' : 'x'.slice(1)));
let c = 0;
for (let i = 0; i < names.length; i++) if (names[i]) c++;
let d = 0;
for (let i = 0; i < names.length; i++) if (!names[i] || names[i] === 'n1') d++;
console.log(c, d);

// Each element is a rope no read has flattened when the hot loop first
// compares it, against a constant, a local and as a value.
const pre = 'm'.repeat(40), ropes = [];
for (let i = 0; i < 12; i++) ropes.push(i % 2 ? pre + 'z'.repeat(i) : 'a'.repeat(40) + pre);
function cmpRopes(rs, k) {
  let m = 0;
  for (let i = 0; i < rs.length; i++) {
    const a = rs[i], pad = 'q';
    if (a < 'mn') m = m + 1;
    if (k < a) m = m + 10;
    const v = a >= k ? 'y' : '';
    if (v) m = m + 100;
    if (a !== k) m = m + 1000;
    if (pad < a) m = m + 10000;
  }
  return m;
}
console.log(cmpRopes(ropes, 'mm'), cmpRopes(ropes.map(r => r + ''), 'b'));
