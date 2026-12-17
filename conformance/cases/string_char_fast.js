// charCodeAt, codePointAt, charAt and at answer an integer index inside a
// string receiver directly; every other call (a fraction, a negative or
// missing index, a string index, a surrogate, a non ASCII unit, a non
// string receiver) runs the full method.
const subjects = ['', 'abc', 'é\u{1F600}z', '\uD800x\uDC00'];
let rope = 'ab';
for (let i = 0; i < 6; i++) rope = rope + String.fromCharCode(99 + i);
subjects.push(rope);
const idx = [0, 1, 2, 3, 7, -1, 1.5, -0, NaN, Infinity, '1', undefined, null, true];
for (const s of subjects) {
  const row = [];
  for (const i of idx) {
    row.push([s.charCodeAt(i), s.codePointAt(i), s.charAt(i), s.at(i)].join('/'));
  }
  console.log(JSON.stringify(s), row.join(' '));
  console.log(s.charCodeAt(), s.charAt(), s.at(), s.codePointAt());
}
function hash(s) {
  let h = 0;
  for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) | 0;
  return h;
}
function upper(s) {
  let n = 0;
  for (let i = 0; i < s.length; i++) {
    const c = s.charAt(i);
    if (c >= 'A' && c <= 'Z') n++;
  }
  return n;
}
console.log(hash('hello world'), hash(rope), hash('é\u{1F600}'), upper('Hello World ÉX'));
console.log(String.prototype.charCodeAt.call(123, 1), String.prototype.charAt.call(true, 0), String.prototype.at.call(45, -1));
const orig = String.prototype.charCodeAt;
String.prototype.charCodeAt = function (i) { return 'p' + i; };
console.log('abc'.charCodeAt(1));
String.prototype.charCodeAt = orig;
console.log('abc'.charCodeAt(1), 'abc'.charCodeAt(1, 9));
Number.prototype.cc = String.prototype.charCodeAt;
Number.prototype.ch = String.prototype.charAt;
Boolean.prototype.at2 = String.prototype.at;
console.log((123).cc(1), (4.5).ch(1), true.at2(-1));
