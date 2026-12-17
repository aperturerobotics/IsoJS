// A mapped typed array whose bytes pass the array limit (10,000,000) is a
// RangeError, though its element count is under it.
let s = '';
try { new Float64Array(1250001).map((x) => x); } catch (e) { s = e.constructor.name + ': ' + e.message; }
console.log(s);
