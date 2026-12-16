// limits: heap=2000000
const keep = [];
while (true) keep.push({ a: 1, b: 2, c: [keep.length] });
