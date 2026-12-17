// String code unit reads and strict equality run in the hot loop: an all
// ASCII flat string reads its units there, and a strict equality of any two
// values compares there; anything else leaves for the full step.
function count(s, c) {
  let n = 0;
  for (let i = 0; i < s.length; i++) {
    if (s[i] === c) n++;
  }
  return n;
}
let rope = '';
for (let i = 0; i < 300; i++) rope += 'abc'[i % 3];
console.log(count('banana', 'a'), count(rope, 'b'), count(rope, 'bc'), count('', 'a'));
console.log(count('héllo wörld', 'l'), count('\u{1F600}a\u{1F600}', 'a'), count('\u{1F600}', '\ud83d'));

function codes(s) {
  let out = '';
  for (let i = -1; i <= s.length; i++) {
    const c = s[i];
    out += c === undefined ? '_' : c;
  }
  return out;
}
console.log(codes('xyz'), codes('été'), codes(''));

function odd(s) {
  let out = '';
  for (let i = 0; i < 4; i += 0.5) out += String(s[i]) + ',';
  return out + s[-0] + s['1'] + s[1e10];
}
console.log(odd('abcd'));

function eq(a, b) {
  let r = '';
  for (let i = 0; i < 3; i++) {
    r += (a === b ? 'T' : 'F') + (a !== b ? 't' : 'f');
    if (a === b) r += '=';
    if (a !== b) r += '!';
    const ne = a !== b;
    const e = a === b;
    if (ne) r += 'n';
    if (e) r += 'e';
  }
  return r;
}
const o = {};
const sym = Symbol.iterator;
const pairs = [
  ['ab', 'a' + 'b'], ['ab', 'abc'.slice(0, 2)], ['ab', 'ba'], ['', ''], ['1', 1],
  [NaN, NaN], [0, -0], [1n, 1n], [1n, 2n], [1n, 1], [true, true], [true, 1],
  [null, null], [null, undefined], [undefined, undefined], [o, o], [o, {}],
  [sym, sym], [sym, Symbol.toPrimitive], ['é', 'é'], ['\ud83d', '\u{1F600}'[0]],
];
function tally(a, b) {
  let n = 0;
  let m = 0;
  for (let i = 0; i < 5; i++) {
    const ne = a !== b;
    const e = a === b;
    if (ne) n++;
    if (e) m++;
  }
  return n + ':' + m;
}
for (const [a, b] of pairs) console.log(eq(a, b), tally(a, b));

function find(words, w) {
  let at = -1;
  for (let i = 0; i < words.length; i++) {
    if (words[i] === w) at = i;
    if (words[i] !== w) at += 0;
  }
  return at;
}
console.log(find(['a', 'b', 'c', 'b'], 'b'), find(['x'], 'y'), find([1, '1', true], '1'));

function counts(s) {
  const seen = {};
  let n = 0;
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (c === ' ') continue;
    n++;
    seen[c] = (seen[c] || 0) + 1;
  }
  return n + ' ' + JSON.stringify(seen);
}
console.log(counts('the quick brown fox'));
