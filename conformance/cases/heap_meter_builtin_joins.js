// gc: on
// limits: heap=3000000
// replace with a callback and Array.prototype.toLocaleString join through
// the heap meter; the last loop keeps every string a replace callback
// joins until the heap limit ends the run.
console.log('abcabc'.replace(/b/g, () => 'XY'));
console.log('a-b-c'.replaceAll('-', (m) => m + m));
console.log([1, 'x', 2.5, null].toLocaleString());
let s = 'q'.repeat(1000);
const keep = [];
for (let i = 0; i < 400; i++) {
  s = ('<' + s).replace(/q+/g, (m) => m + 'qqqqqqqqqq');
  keep.push(s);
  if (i % 50 === 0) console.log(i, s.length);
}
console.log('done', keep.length);
