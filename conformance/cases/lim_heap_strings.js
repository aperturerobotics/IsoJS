// limits: heap=2000000
let s = "x";
const keep = [];
while (true) { s = s + s.length; keep.push(s); }
